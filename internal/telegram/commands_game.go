package telegram

import (
	"context"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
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
	ctx = withLanguage(ctx, h.languageFor(ctx, msg.From))
	if msg.SenderChat != nil {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetIdentifiable), nil)
		return
	}
	if msg.Chat.Type != "group" && msg.Chat.Type != "supergroup" {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.GroupOnlyShort), nil)
		return
	}
	if msg.IsTopicMessage {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrForumTopicReset), nil)
		return
	}

	actorID := uno.PlayerID(msg.From.ID)
	chatID := game.ChatID(msg.Chat.ID)
	isOwner := false
	if summary, err := h.service.FindChatGame(ctx, chatID); err == nil {
		isOwner = summary.OwnerID == actorID
	}
	// The bot owner (OWNER_ID) resets as if they were a group admin.
	isAdmin := isBotOwner(h.ownerID, msg.From.ID)
	if !isOwner && !isAdmin {
		roleCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		member, err := h.bot.GetChatMember(roleCtx, &telego.GetChatMemberParams{
			ChatID: telego.ChatID{ID: msg.Chat.ID},
			UserID: msg.From.ID,
		})
		cancel()
		if err != nil {
			h.logger.WarnContext(ctx, "failed to verify reset permission", "chat_id", chatID, "user_id", actorID, "error", err.Error())
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetAdminCheckFailed), nil)
			return
		}
		if member != nil {
			status := member.MemberStatus()
			isAdmin = status == telego.MemberStatusCreator || status == telego.MemberStatusAdministrator
		}
		if !isAdmin {
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetOnlyOwnerAdmin), nil)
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
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetAuthChanged), nil)
			return
		}
		h.logger.ErrorContext(ctx, "failed to reset chat state", "chat_id", chatID, "user_id", actorID, "error", err.Error())
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetFailed), nil)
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
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetQueueRenewed), nil)
		return
	}
	h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ResetDone), nil)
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
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrGameInProgress), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrCreateGame), nil)
		return
	}
	if outcome.ReplacedGameID != "" {
		h.tokens.InvalidateGame(outcome.ReplacedGameID)
	}

	h.reply(ctx, int64(chatID), h.renderer.RenderLobby(langFrom(ctx), outcome.View), h.gameMarkup(langFrom(ctx), outcome.View))
}

func (h *CommandHandler) handleEntrar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoOpenGame), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrFetchGame), nil)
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
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrAlreadyFinishedJoin), nil)
		case errors.Is(err, uno.ErrAlreadyJoined):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrAlreadyJoined), nil)
		case errors.Is(err, game.ErrRoomLocked):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrRoomLockedJoin), nil)
		case errors.Is(err, uno.ErrPlayerLimit):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrPlayerLimit), nil)
		case errors.Is(err, uno.ErrGameFinished), errors.Is(err, game.ErrGameClosed):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrGameFinished), nil)
		case errors.Is(err, uno.ErrLobbyClosed):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrLateJoin), nil)
		default:
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrJoinGame), nil)
		}
		return
	}

	if outcome.View.Phase == uno.Lobby {
		// Confirmation only, in reply to the /join command. The lobby
		// message was already posted by /newgame (its start button stays
		// valid); resending it on every join just repeats it in the chat.
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.JoinedGame), nil)
	} else {
		msg := i18n.T(langFrom(ctx), i18n.JoinedGame)
		if turn := h.renderer.RenderTurn(langFrom(ctx), outcome.View); turn != "" {
			msg += "\n\n" + turn
		}
		h.reply(ctx, int64(chatID), msg, h.gameMarkup(langFrom(ctx), outcome.View))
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
	lang := langFrom(ctx)
	text := i18n.T(lang, i18n.GameStartedTitle)
	if turn := renderer.RenderDecision(lang, view); turn != "" {
		text += "\n\n" + turn
	}
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: int64(chatID)},
		Text:      text,
		ParseMode: "HTML",
	}
	if markup := makeGameButtons(lang, view); markup != nil {
		params.ReplyMarkup = markup
	}
	_, _ = bot.SendMessage(ctx, params)
}

func (h *CommandHandler) handleIniciar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoOpenGame), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrFetchGame), nil)
		return
	}

	if summary.Phase != uno.Lobby {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrGameAlreadyStarted), nil)
		return
	}

	outcome, err := startGame(ctx, h.service, h.bot, actorID, chatID, summary.GameID, summary.Revision)
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.OnlyJoinedCanStart, commandName(cmdJoin)), nil)
		case errors.Is(err, uno.ErrNotEnoughPlayers):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.NeedTwoPlayers), nil)
		default:
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrStartGame), nil)
		}
		return
	}

	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
}

func (h *CommandHandler) handleCancelar(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoActiveGame), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrFetchGame), nil)
		return
	}

	// The bot owner (OWNER_ID) cancels as if they were a group admin.
	isAdmin := isBotOwner(h.ownerID, int64(actorID))
	isCreatorOrOwner := actorID == summary.OwnerID || actorID == summary.CreatorID
	if !isCreatorOrOwner && !isAdmin {
		membership, err := lookupMembershipAPI(ctx, h.bot, int64(chatID), int64(actorID))
		if err != nil {
			h.logger.WarnContext(ctx, "failed to verify cancel permission", "chat_id", chatID, "user_id", actorID, "error", err.Error())
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.CancelAdminCheckFailed), nil)
			return
		}
		isAdmin = membership.Admin
		if !isAdmin {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.CancelOnlyOwnerAdmin), nil)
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
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.CancelOnlyOwnerAdmin), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrCancelGame), nil)
		return
	}

	h.tokens.InvalidateGame(summary.GameID)
	if isAdmin && !isCreatorOrOwner {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.CancelledByAdmin), nil)
	} else {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.CancelledByOwner), nil)
	}
}

func (h *CommandHandler) handleSair(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoActiveGame), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrFetchGame), nil)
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
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNotInGame), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrLeaveGame), nil)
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
		msg := i18n.T(langFrom(ctx), i18n.LeftGame, h.renderer.PlayerLink(langFrom(ctx), actorID, outcome.View)) +
			"\n\n" + h.renderer.RenderPublicState(langFrom(ctx), outcome.View)
		h.reply(ctx, int64(chatID), msg, nil)
	} else {
		msg := i18n.T(langFrom(ctx), i18n.LeftGame, h.renderer.PlayerLink(langFrom(ctx), actorID, outcome.View))
		if turn := h.renderer.RenderTurn(langFrom(ctx), outcome.View); turn != "" {
			msg += "\n\n" + turn
		}
		h.reply(ctx, int64(chatID), msg, h.gameMarkup(langFrom(ctx), outcome.View))
	}
}

func (h *CommandHandler) handleEstado(ctx context.Context, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		if errors.Is(err, game.ErrNoActiveGame) || errors.Is(err, game.ErrGameNotFound) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoGameRecent), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrFetchGame), nil)
		return
	}

	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrGameState), nil)
		return
	}

	if view.Phase == uno.Lobby {
		h.reply(ctx, int64(chatID), h.renderer.RenderLobby(langFrom(ctx), view), makeGameButtons(langFrom(ctx), view))
	} else {
		h.reply(ctx, int64(chatID), h.renderer.RenderPublicState(langFrom(ctx), view), makeGameButtons(langFrom(ctx), view))
	}
}

func (h *CommandHandler) handleRoomLock(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID, locked bool) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoActiveGame), nil)
		return
	}
	_, changed, err := h.service.SetLocked(ctx, game.Actor{PlayerID: actorID, ChatID: chatID}, summary.GameID, locked)
	if err != nil {
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.LockOnlyOwner), nil)
		} else {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrChangeEntries), nil)
		}
		return
	}
	text := i18n.T(langFrom(ctx), i18n.RoomUnlocked)
	if locked {
		text = i18n.T(langFrom(ctx), i18n.RoomLocked)
	}
	if !changed {
		text = i18n.T(langFrom(ctx), i18n.RoomAlreadyOpen)
		if locked {
			text = i18n.T(langFrom(ctx), i18n.RoomAlreadyLocked)
		}
	}
	h.reply(ctx, int64(chatID), text, nil)
}

// handlePular advances the turn of a player who is stuck. Only the owner of
// the game or an administrator of the chat may ask for it.
func (h *CommandHandler) handlePular(ctx context.Context, actorID uno.PlayerID, chatID game.ChatID) {
	summary, err := h.service.FindChatGame(ctx, chatID)
	if err != nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoActiveGame), nil)
		return
	}
	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrConsultGame), nil)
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
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.SkipWait, seconds), nil)
			return
		}
		if errors.Is(err, game.ErrForbidden) {
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.SkipOnlyPlayers), nil)
			return
		}
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrSkipTurn), nil)
		return
	}
	h.reply(ctx, int64(chatID), h.renderer.RenderSkipNotice(langFrom(ctx), actorID, action, outcome), nil)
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
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrNoActiveGame), nil)
		return
	}
	if msg.ReplyToMessage == nil || msg.ReplyToMessage.From == nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.KickReplyHint), nil)
		return
	}
	target := uno.PlayerID(msg.ReplyToMessage.From.ID)
	if target == actorID {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.KickUseLeave), nil)
		return
	}
	view, err := h.service.PublicView(ctx, summary.GameID)
	if err != nil {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrConsultGame), nil)
		return
	}
	isAdmin := h.isChatAdmin(ctx, actorID, chatID)
	actor := game.Actor{PlayerID: actorID, ChatID: chatID, ChatAdmin: isAdmin}
	if !isAdmin && view.OwnerID != actorID {
		h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.KickOnlyOwnerAdmin), nil)
		return
	}
	outcome, err := h.service.Apply(ctx, actor, summary.GameID, uno.Action{Type: uno.KickPlayer, PlayerID: actorID, TargetID: target, Revision: view.Revision})
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.KickOnlyOwnerAdmin), nil)
		case errors.Is(err, uno.ErrUnknownPlayer):
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.KickNotInGame), nil)
		default:
			h.reply(ctx, int64(chatID), i18n.T(langFrom(ctx), i18n.ErrKickPlayer), nil)
		}
		return
	}
	h.tokens.InvalidateUserGame(summary.GameID, target)
	text := i18n.T(langFrom(ctx), i18n.KickedPlayer, h.renderer.PlayerLink(langFrom(ctx), target, outcome.View))
	h.reply(ctx, int64(chatID), text, nil)
}
