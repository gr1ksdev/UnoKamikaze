package telegram

import (
	"context"
	"errors"
	"fmt"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
	"log/slog"
	"math"
	"time"
)

func (h *CommandHandler) HandleReset(ctx context.Context, msg *telego.Message, resetExecution func()) {
	if msg == nil || msg.From == nil || msg.From.IsBot {
		return
	}
	ctx = withReplyTo(ctx, msg.MessageID)
	cmdName, _, ok := parseMessageCommand(msg, h.botUsername)
	if !ok || cmdName != "reset" {
		return
	}
	if msg.SenderChat != nil {
		h.reply(ctx, msg.Chat.ID, "⚠️ O /reset deve ser executado por um administrador identificável, não como canal ou administrador anônimo.", nil)
		return
	}
	if msg.Chat.Type != "group" && msg.Chat.Type != "supergroup" {
		h.reply(ctx, msg.Chat.ID, "⚠️ Este comando só pode ser utilizado em grupos.", nil)
		return
	}
	if msg.IsTopicMessage {
		h.reply(ctx, msg.Chat.ID, "⚠️ Tópicos de fórum ainda não são suportados. Execute /reset no chat geral do grupo.", nil)
		return
	}

	actorID := uno.PlayerID(msg.From.ID)
	chatID := game.ChatID(msg.Chat.ID)
	isOwner := false
	if summary, err := h.service.FindChatGame(ctx, chatID); err == nil {
		isOwner = summary.OwnerID == actorID
	}
	isAdmin := false
	if !isOwner {
		roleCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		member, err := h.bot.GetChatMember(roleCtx, &telego.GetChatMemberParams{
			ChatID: telego.ChatID{ID: msg.Chat.ID},
			UserID: msg.From.ID,
		})
		cancel()
		if err != nil {
			h.logger.WarnContext(ctx, "failed to verify reset permission", "chat_id", chatID, "user_id", actorID, "error", err.Error())
			h.reply(ctx, msg.Chat.ID, "❌ Não foi possível confirmar sua permissão de administrador. O responsável atual ainda pode usar /reset.", nil)
			return
		}
		if member != nil {
			status := member.MemberStatus()
			isAdmin = status == telego.MemberStatusCreator || status == telego.MemberStatusAdministrator
		}
		if !isAdmin {
			h.reply(ctx, msg.Chat.ID, "⚠️ Apenas o responsável pela partida ou um administrador do grupo pode usar /reset.", nil)
			return
		}
	}

	if resetExecution != nil {
		resetExecution()
	}
	resetCtx, cancelReset := context.WithTimeout(ctx, 10*time.Second)
	result, err := h.service.ResetChat(resetCtx, game.Actor{PlayerID: actorID, ChatID: chatID, ChatAdmin: isAdmin})
	cancelReset()
	if err != nil {
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, msg.Chat.ID, "⚠️ Sua autorização mudou antes do reset. Tente novamente como administrador do grupo.", nil)
			return
		}
		h.logger.ErrorContext(ctx, "failed to reset chat state", "chat_id", chatID, "user_id", actorID, "error", err.Error())
		h.reply(ctx, msg.Chat.ID, "❌ Não foi possível resetar o estado deste grupo.", nil)
		return
	}
	for _, gameID := range result.GameIDs {
		h.tokens.InvalidateGame(gameID)
	}
	h.logger.WarnContext(ctx, "chat state reset",
		"chat_id", chatID,
		"user_id", actorID,
		"removed_games", len(result.GameIDs),
		"removed_active", result.RemovedActive,
		"removed_history", result.RemovedHistory,
	)
	if len(result.GameIDs) == 0 {
		h.reply(ctx, msg.Chat.ID, "♻️ <b>A fila deste grupo foi renovada.</b> Não havia partida ou histórico para remover. Use /newgame para iniciar.", nil)
		return
	}
	h.reply(ctx, msg.Chat.ID, "♻️ <b>Estado deste grupo resetado.</b> Tarefas e botões antigos foram invalidados. Use /newgame para iniciar uma nova partida.", nil)
}

func (h *CommandHandler) handleNovoObserved(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID, chatTitle string, user *telego.User) {
	config := groups.Defaults(int64(chatID))
	if h.groupConfigs != nil {
		loaded, err := h.groupConfigs.GetOrCreateGroupConfig(ctx, int64(chatID))
		if err != nil {
			// Creation must not break because of configuration: fall back to
			// defaults (inherit the global hand-swap setting, itself on).
			h.logger.Warn("failed to load group config; using defaults", "chat_id", chatID, "error", err)
		} else {
			config = loaded
		}
	}
	if user != nil {
		// Same cached observation the message/callback paths already use:
		// the sender was observed moments ago, so this is normally free.
		observeGroupUserWithCache(ctx, h.groupConfigs, h.knownUsers, h.observedCache, &h.ensuredChats, int64(chatID), user)
	}
	req := game.CreateRequest{
		GroupConfig:  config.Snapshot(),
		ChatName:     chatTitle,
		Rules:        h.rulesForGroup(ctx, config),
		ReplaceLobby: true,
	}
	actor := game.Actor{PlayerID: actorID, ChatID: chatID}

	outcome, err := h.service.Create(ctx, actor, req)
	if err != nil {
		if errors.Is(err, game.ErrChatOccupied) {
			h.reply(ctx, int64(chatID), "⚠️ Já existe uma partida iniciada em andamento neste grupo.\nUse /state para ver ou /kill para encerrar.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Não foi possível criar a partida. Tente novamente.", nil)
		return
	}
	if outcome.ReplacedGameID != "" {
		h.tokens.InvalidateGame(outcome.ReplacedGameID)
	}

	h.reply(ctx, int64(chatID), h.renderer.RenderLobby(outcome.View), h.gameMarkup(outcome.View))
}

func (h *CommandHandler) handleEntrar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida aberta neste grupo. Use /newgame para criar uma.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Erro ao buscar partida.", nil)
		return
	}

	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	action := uno.Action{
		Type:     uno.JoinGame,
		PlayerID: actorID,
		Revision: summary.Revision,
	}

	outcome, err := h.service.Apply(ctx, actor, summary.GameID, action)
	if errors.Is(err, uno.ErrStaleRevision) {
		// Retry once with updated summary
		if freshSummary, freshErr := h.service.FindChatGame(ctx, chatID); freshErr == nil {
			action.Revision = freshSummary.Revision
			outcome, err = h.service.Apply(ctx, actor, freshSummary.GameID, action)
		}
	}

	if err != nil {
		switch {
		case errors.Is(err, uno.ErrAlreadyFinished):
			h.reply(ctx, int64(chatID), "🏁 Você já terminou esta partida e não pode entrar novamente.", nil)
		case errors.Is(err, uno.ErrAlreadyJoined):
			h.reply(ctx, int64(chatID), "⚠️ Você já está inscrito nesta partida!", nil)
		case errors.Is(err, game.ErrRoomLocked):
			h.reply(ctx, int64(chatID), "🔒 Esta partida está trancada e não aceita novos jogadores.", nil)
		case errors.Is(err, uno.ErrPlayerLimit):
			h.reply(ctx, int64(chatID), "⚠️ A partida já atingiu o limite de 10 jogadores.", nil)
		case errors.Is(err, uno.ErrGameFinished), errors.Is(err, game.ErrGameClosed):
			h.reply(ctx, int64(chatID), "⚠️ A partida já foi finalizada.", nil)
		case errors.Is(err, uno.ErrLobbyClosed):
			h.reply(ctx, int64(chatID), "⚠️ Esta partida não permite entrada tardia.", nil)
		default:
			h.reply(ctx, int64(chatID), "❌ Não foi possível entrar na partida.", nil)
		}
		return
	}

	if outcome.View.Phase == uno.Lobby {
		// Confirmation in reply to the /join command, then the lobby
		// message again so the group sees how to enter and start.
		h.reply(ctx, int64(chatID), "Você entrou na partida", nil)
		h.reply(ctx, int64(chatID), h.renderer.RenderLobby(outcome.View), h.gameMarkup(outcome.View))
	} else {
		msg := "Você entrou na partida"
		if turn := h.renderer.RenderTurn(outcome.View); turn != "" {
			msg += "\n\n" + turn
		}
		h.reply(ctx, int64(chatID), msg, h.gameMarkup(outcome.View))
	}
}

// startGame is shared by the text command and the lobby button. It applies
// the start action and posts the initial top-card sticker.
func startGame(ctx context.Context, svc *game.Service, bot BotAPI, actorID uno.PlayerID, chatID game.ChatID, gameID uno.GameID, revision uint64) (game.Outcome, error) {
	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	outcome, err := svc.Apply(ctx, actor, gameID, uno.Action{
		Type:     uno.StartGame,
		PlayerID: actorID,
		Revision: revision,
	})
	if err != nil {
		return game.Outcome{}, err
	}
	if outcome.View.TopCard != nil {
		stickerID := GetCardStickerID(*outcome.View.TopCard)
		if stickerID != "" {
			if _, err := bot.SendSticker(ctx, &telego.SendStickerParams{
				ChatID:  telego.ChatID{ID: int64(chatID)},
				Sticker: telego.InputFile{FileID: stickerID},
			}); err != nil {
				slog.Default().WarnContext(ctx, "failed to send initial top card sticker", "chat_id", chatID, "error", err.Error())
			}
		}
	}
	return outcome, nil
}

// sendStartFlow posts the normal game-start message: a short announcement and
// whose decision is pending — the turn, or the colour choice when the
// opening card is a wild. The top-card sticker is sent separately by
// startGame.
func sendStartFlow(ctx context.Context, bot BotAPI, renderer *Renderer, chatID game.ChatID, view game.PublicGameView) {
	text := "🚀 <b>Partida iniciada!</b>"
	if turn := renderer.RenderDecision(view); turn != "" {
		text += "\n\n" + turn
	}
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: int64(chatID)},
		Text:      text,
		ParseMode: "HTML",
	}
	if markup := makeGameButtons(view); markup != nil {
		params.ReplyMarkup = markup
	}
	_, _ = bot.SendMessage(ctx, params)
}

func (h *CommandHandler) handleIniciar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida aberta neste grupo. Use /newgame para criar uma.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Erro ao buscar partida.", nil)
		return
	}

	if summary.Phase != uno.Lobby {
		h.reply(ctx, int64(chatID), "⚠️ A partida já foi iniciada!", nil)
		return
	}

	outcome, err := startGame(ctx, h.service, h.bot, actorID, chatID, summary.GameID, summary.Revision)
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			h.reply(ctx, int64(chatID), "⚠️ Apenas jogadores inscritos podem iniciar a partida. Use "+commandName(cmdJoin)+" para entrar.", nil)
		case errors.Is(err, uno.ErrNotEnoughPlayers):
			h.reply(ctx, int64(chatID), "⚠️ São necessários pelo menos 2 jogadores inscritos para iniciar.", nil)
		default:
			h.reply(ctx, int64(chatID), "❌ Não foi possível iniciar a partida.", nil)
		}
		return
	}

	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
}

func (h *CommandHandler) handleCancelar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa encontrada neste grupo.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Erro ao buscar partida.", nil)
		return
	}

	isAdmin := false
	isCreatorOrOwner := actorID == summary.OwnerID || actorID == summary.CreatorID
	if !isCreatorOrOwner {
		membership, err := lookupMembershipAPI(ctx, h.bot, int64(chatID), int64(actorID))
		if err != nil {
			h.logger.WarnContext(ctx, "failed to verify cancel permission", "chat_id", chatID, "user_id", actorID, "error", err.Error())
			h.reply(ctx, int64(chatID), "❌ Não foi possível confirmar sua permissão no grupo. O criador ou responsável ainda pode cancelar.", nil)
			return
		}
		isAdmin = membership.Admin
		if !isAdmin {
			h.reply(ctx, int64(chatID), "⚠️ Apenas o responsável pela partida ou um administrador do grupo pode cancelá-la.", nil)
			return
		}
	}

	actor := game.Actor{PlayerID: actorID, ChatID: chatID, ChatAdmin: isAdmin}
	action := uno.Action{
		Type:     uno.CancelGame,
		PlayerID: actorID,
		Revision: summary.Revision,
	}

	_, err = h.service.Apply(ctx, actor, summary.GameID, action)
	if err != nil {
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, int64(chatID), "⚠️ Apenas o responsável pela partida ou um administrador do grupo pode cancelá-la.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Não foi possível cancelar a partida.", nil)
		return
	}

	h.tokens.InvalidateGame(summary.GameID)
	if isAdmin && !isCreatorOrOwner {
		h.reply(ctx, int64(chatID), "🛑 <b>Partida cancelada por um administrador.</b>", nil)
	} else {
		h.reply(ctx, int64(chatID), "🛑 <b>Partida cancelada pelo responsável.</b>", nil)
	}
}

func (h *CommandHandler) handleSair(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa encontrada neste grupo.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Erro ao buscar partida.", nil)
		return
	}

	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	action := uno.Action{
		Type:     uno.LeaveGame,
		PlayerID: actorID,
		Revision: summary.Revision,
	}

	outcome, err := h.service.Apply(ctx, actor, summary.GameID, action)
	if err != nil {
		if errors.Is(err, uno.ErrUnknownPlayer) || errors.Is(err, game.ErrNotParticipant) {
			h.reply(ctx, int64(chatID), "⚠️ Você não está participando desta partida.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Não foi possível sair da partida.", nil)
		return
	}

	var notify func()
	if h.finalize != nil {
		notify = h.finalize(ctx, outcome)
	}
	h.tokens.InvalidateUserGame(summary.GameID, actorID)
	if notify != nil {
		h.tokens.InvalidateGame(summary.GameID)
		notify()
		return
	}

	if outcome.View.Closed {
		h.tokens.InvalidateGame(summary.GameID)
		msg := fmt.Sprintf("👋 %s saiu da partida.\n\n%s",
			h.renderer.PlayerLink(actorID, outcome.View),
			h.renderer.RenderPublicState(outcome.View),
		)
		h.reply(ctx, int64(chatID), msg, nil)
	} else {
		msg := fmt.Sprintf("👋 %s saiu da partida.", h.renderer.PlayerLink(actorID, outcome.View))
		if turn := h.renderer.RenderTurn(outcome.View); turn != "" {
			msg += "\n\n" + turn
		}
		h.reply(ctx, int64(chatID), msg, h.gameMarkup(outcome.View))
	}
}

func (h *CommandHandler) handleEstado(ctx context.Context, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa ou recente encontrada neste grupo. Use /newgame para criar uma.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "❌ Erro ao buscar partida.", nil)
		return
	}

	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), "❌ Erro ao consultar estado da partida.", nil)
		return
	}

	if view.Phase == uno.Lobby {
		h.reply(ctx, int64(chatID), h.renderer.RenderLobby(view), makeGameButtons(view))
	} else {
		h.reply(ctx, int64(chatID), h.renderer.RenderPublicState(view), makeGameButtons(view))
	}
}

func (h *CommandHandler) handleRoomLock(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID, locked bool) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa encontrada neste grupo.", nil)
		return
	}
	_, changed, err := h.service.SetLocked(ctx, game.Actor{PlayerID: actorID, ChatID: chatID}, summary.GameID, locked)
	if err != nil {
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, int64(chatID), "⚠️ Apenas o responsável pela partida pode trancar ou destrancar.", nil)
		} else {
			h.reply(ctx, int64(chatID), "⚠️ Não foi possível alterar as entradas desta partida.", nil)
		}
		return
	}
	text := "🔓 A partida foi destrancada.\nNovos jogadores podem entrar novamente."
	if locked {
		text = "🔒 A partida foi trancada.\nNovos jogadores não poderão entrar."
	}
	if !changed {
		text = "🔓 A partida já está aberta."
		if locked {
			text = "🔒 A partida já está trancada."
		}
	}
	h.reply(ctx, int64(chatID), text, nil)
}

// handlePular advances the turn of a player who is stuck. Only the owner of
// the game or an administrator of the chat may ask for it.
func (h *CommandHandler) handlePular(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa encontrada neste grupo.", nil)
		return
	}
	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), "⚠️ Não foi possível consultar a partida.", nil)
		return
	}
	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	action := uno.Action{Type: uno.PenaltySkip, PlayerID: actorID, Revision: view.Revision}
	outcome, err := h.service.Apply(ctx, actor, summary.GameID, action)
	if err != nil {
		var early *game.ErrSkipTooEarly
		if errors.As(err, &early) {
			seconds := int(math.Ceil(early.Wait.Seconds()))
			if seconds < 1 {
				seconds = 1
			}
			h.reply(ctx, int64(chatID), fmt.Sprintf("⏰ Aguarde %ds antes de pular.", seconds), nil)
			return
		}
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, int64(chatID), "⚠️ Apenas quem está participando da partida pode pular o turno.", nil)
			return
		}
		h.reply(ctx, int64(chatID), "⚠️ Não foi possível pular o turno agora.", nil)
		return
	}
	h.reply(ctx, int64(chatID), h.renderer.RenderSkipNotice(actorID, action, outcome), nil)
}

// handleExpulsar removes another participant from the game. The target is the
// author of the message the command replies to.
func (h *CommandHandler) handleExpulsar(ctx context.Context, msg *telego.Message) {
	if msg == nil || msg.From == nil {
		return
	}
	chatID := game.ChatID(msg.Chat.ID)
	actorID := uno.PlayerID(msg.From.ID)
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		h.reply(ctx, int64(chatID), "⚠️ Nenhuma partida ativa encontrada neste grupo.", nil)
		return
	}
	if msg.ReplyToMessage == nil || msg.ReplyToMessage.From == nil {
		h.reply(ctx, int64(chatID), "⚠️ Responda à mensagem do jogador que deseja expulsar.", nil)
		return
	}
	target := uno.PlayerID(msg.ReplyToMessage.From.ID)
	if target == actorID {
		h.reply(ctx, int64(chatID), "⚠️ Use /leave para sair da partida.", nil)
		return
	}
	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), "⚠️ Não foi possível consultar a partida.", nil)
		return
	}
	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	if !h.isChatAdmin(ctx, actorID, chatID) && view.OwnerID != actorID {
		h.reply(ctx, int64(chatID), "⚠️ Apenas o responsável pela partida ou um administrador pode expulsar jogadores.", nil)
		return
	}
	outcome, err := h.service.Apply(ctx, actor, summary.GameID, uno.Action{Type: uno.KickPlayer, PlayerID: actorID, TargetID: target, Revision: view.Revision})
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			h.reply(ctx, int64(chatID), "⚠️ Apenas o responsável pela partida ou um administrador pode expulsar jogadores.", nil)
		case errors.Is(err, uno.ErrUnknownPlayer):
			h.reply(ctx, int64(chatID), "⚠️ Esse jogador não está participando da partida.", nil)
		default:
			h.reply(ctx, int64(chatID), "⚠️ Não foi possível expulsar o jogador agora.", nil)
		}
		return
	}
	h.tokens.InvalidateUserGame(summary.GameID, target)
	text := fmt.Sprintf("🚫 %s foi expulso da partida.", h.renderer.PlayerLink(target, outcome.View))
	h.reply(ctx, int64(chatID), text, nil)
}
