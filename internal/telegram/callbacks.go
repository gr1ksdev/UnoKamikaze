package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

type CallbackHandler struct {
	bot            BotAPI
	service        *game.Service
	renderer       *Renderer
	tokens         *TokenStore
	current        *currentGameTracker
	x1Tracker      *x1Tracker
	logger         *slog.Logger
	groupsService  *groups.Service
	globalSettings groups.GlobalRepository
	ownerID        int64
	knownUsers     groups.UserRepository
	rankingImports rankingimport.Repository
	observedCache  *observedUserCache
	ensuredChats   *sync.Map
	botUsername    string
	languages      LanguageStore
	langCache      *sync.Map
	// startSender re-sends the private /start after a language change;
	// wired to CommandHandler.sendStart in New.
	startSender func(ctx context.Context, chatID int64, lang i18n.Lang)
}

func (h *CallbackHandler) SetGroupsService(s *groups.Service) {
	h.groupsService = s
}

func (h *CallbackHandler) getGroupsService() *groups.Service {
	return h.groupsService
}

func NewCallbackHandler(
	bot BotAPI,
	service *game.Service,
	renderer *Renderer,
	tokens *TokenStore,
	logger *slog.Logger,
) *CallbackHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CallbackHandler{
		bot:      bot,
		service:  service,
		renderer: renderer,
		tokens:   tokens,
		logger:   logger,
	}
}

func (h *CallbackHandler) HandleCallback(ctx context.Context, cq *telego.CallbackQuery) {
	if cq == nil {
		return
	}

	data := strings.TrimSpace(cq.Data)
	if data == "" {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
		})
		return
	}

	if cq.Message != nil && (cq.Message.GetChat().Type == "group" || cq.Message.GetChat().Type == "supergroup") {
		var groupConfigs groups.Repository
		if h.groupsService != nil {
			groupConfigs = h.groupsService.Repository
		}
		observeGroupUserWithCache(ctx, groupConfigs, h.knownUsers, h.observedCache, h.ensuredChats, cq.Message.GetChat().ID, &cq.From)
	}

	switch {
	case strings.HasPrefix(data, "menu_"):
		h.handleMenuCallback(ctx, cq, strings.TrimPrefix(data, "menu_"))
	case strings.HasPrefix(data, "lang_"):
		h.handleLanguageCallback(ctx, cq, strings.TrimPrefix(data, "lang_"))
	case strings.HasPrefix(data, "start_"):
		h.handleStartCallback(ctx, cq, strings.TrimPrefix(data, "start_"))
	case strings.HasPrefix(data, "x1enter_"):
		h.handleX1Enter(ctx, cq, strings.TrimPrefix(data, "x1enter_"))
	case strings.HasPrefix(data, "x1play_"):
		h.handleX1Play(ctx, cq, strings.TrimPrefix(data, "x1play_"))
	case strings.HasPrefix(data, "cfg_"):
		h.handleConfigCallback(ctx, cq, data)
	case strings.HasPrefix(data, "gswap_"):
		h.handleGlobalSwapCallback(ctx, cq, data)
	case strings.HasPrefix(data, "imp_"):
		h.handleImportCallback(ctx, cq, data)
	case strings.HasPrefix(data, "view_"):
		// Legacy refresh route: messages sent before the state button was
		// removed may still carry it. It also clears the keyboard of a game
		// that already closed.
		gameID := uno.GameID(strings.TrimPrefix(data, "view_"))
		h.handleRefreshState(ctx, cq, gameID)
	default:
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
		})
	}
}

// handleStartCallback starts a game from the lobby button. Callbacks already
// run inside the chat queue, so the mutation is serialized with every other
// action in that chat.
func (h *CallbackHandler) handleStartCallback(ctx context.Context, cq *telego.CallbackQuery, gameID string) {
	answer := func(text string, alert bool) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            text,
			ShowAlert:       alert,
		})
	}
	if cq.Message == nil || cq.From.ID <= 0 {
		answer("⚠️ Requisição inválida.", true)
		return
	}
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, uno.GameID(gameID))
	if err != nil || view.ChatID != chatID {
		answer("⚠️ Partida não encontrada.", true)
		return
	}
	if view.Phase != uno.Lobby {
		answer("⚠️ A partida já foi iniciada!", true)
		return
	}
	// Same rule as the /start command: joined players (and the owner) may
	// start; spectators may not.
	actorID := uno.PlayerID(cq.From.ID)
	joined := actorID == view.OwnerID
	for _, p := range view.Players {
		if p.ID == actorID && p.Status == uno.Playing {
			joined = true
			break
		}
	}
	if !joined {
		answer("⚠️ Apenas jogadores inscritos podem iniciar a partida. Use "+commandName(cmdJoin)+" para entrar.", true)
		return
	}
	if len(view.Players) < 2 {
		answer("⚠️ São necessários pelo menos 2 jogadores inscritos para iniciar.", true)
		return
	}

	outcome, err := startGame(ctx, h.service, h.bot, uno.PlayerID(cq.From.ID), chatID, view.GameID, view.Revision)
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			answer("⚠️ Apenas jogadores inscritos podem iniciar a partida. Use "+commandName(cmdJoin)+" para entrar.", true)
		case errors.Is(err, uno.ErrStaleRevision):
			answer("⚠️ A partida mudou. Abra o estado novamente.", true)
		default:
			answer("⚠️ Não foi possível iniciar a partida.", true)
		}
		return
	}

	// The lobby message becomes a short receipt with no button at all.
	if cq.Message != nil {
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: int64(chatID)},
			MessageID:   cq.Message.GetMessageID(),
			Text:        "🚀 <b>Partida iniciada!</b>",
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}},
		})
	}
	// The actual game flow goes in a new message, exactly like /start.
	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
	answer("✅ Partida iniciada!", false)
}

// handleRefreshState re-renders a game message on demand.
func (h *CallbackHandler) handleRefreshState(ctx context.Context, cq *telego.CallbackQuery, gameID uno.GameID) {
	view, err := h.service.PublicView(ctx, gameID)
	if err != nil {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            "⚠️ Partida não encontrada.",
		})
		return
	}

	var text string
	if view.Phase == uno.Lobby {
		text = h.renderer.RenderLobby(view)
	} else {
		text = h.renderer.RenderPublicState(view)
	}

	if cq.Message != nil {
		markup := makeGameButtons(view)
		if markup == nil {
			// An explicit empty keyboard removes the buttons of a closed game.
			markup = &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}}
		}
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: cq.Message.GetChat().ID},
			MessageID:   cq.Message.GetMessageID(),
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: markup,
		})
	}

	_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID,
		Text:            "Estado atualizado!",
	})
}

// handleGlobalSwapCallback applies the owner-only /swap buttons. Anyone
// else pressing a forwarded or stale button gets a plain refusal and no
// state changes.
func (h *CallbackHandler) handleGlobalSwapCallback(ctx context.Context, cq *telego.CallbackQuery, data string) {
	answer := func(text string, alert bool) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            text,
			ShowAlert:       alert,
		})
	}
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		return
	}
	chat := cq.Message.GetChat()
	if h.ownerID <= 0 || cq.From.ID != h.ownerID || chat.Type != "private" {
		answer("⚠️ Somente o dono do bot pode alterar o padrão global.", true)
		return
	}
	if h.globalSettings == nil {
		answer("❌ Configuração global não disponível no momento.", true)
		return
	}
	var target bool
	switch data {
	case "gswap_on":
		target = true
	case "gswap_off":
		target = false
	default:
		answer("⚠️ Requisição inválida.", true)
		return
	}
	globalOn, err := h.globalSettings.SetGlobalSwapHands(ctx, target)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to set global swap hands", "error", err)
		answer("❌ Não foi possível alterar o padrão global.", true)
		return
	}
	_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chat.ID},
		MessageID:   cq.Message.GetMessageID(),
		Text:        RenderGlobalSwapConfig(globalOn),
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: makeGlobalSwapButtons(globalOn),
	})
	state := "ligada"
	if !globalOn {
		state = "desligada"
	}
	answer(fmt.Sprintf("Carta 🔀 %s globalmente.", state), false)
}

func (h *CallbackHandler) handleConfigCallback(ctx context.Context, cq *telego.CallbackQuery, data string) {
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		return
	}

	msgChatID := cq.Message.GetChat().ID
	messageID := cq.Message.GetMessageID()
	actorID := cq.From.ID

	parts := strings.Split(data, "_")
	if len(parts) < 3 {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            "⚠️ Requisição inválida.",
			ShowAlert:       true,
		})
		return
	}

	var chatIDStr string
	actionType := parts[1]
	var actionArg string

	switch actionType {
	case "open":
		if len(parts) != 3 {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Requisição inválida.",
				ShowAlert:       true,
			})
			return
		}
		chatIDStr = parts[2]
	case "rank", "lang", "swap":
		if len(parts) != 4 {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Requisição inválida.",
				ShowAlert:       true,
			})
			return
		}
		actionArg = parts[2]
		chatIDStr = parts[3]
	default:
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            "⚠️ Requisição inválida.",
			ShowAlert:       true,
		})
		return
	}

	targetChatID, err := strconv.ParseInt(chatIDStr, 10, 64)
	if err != nil || targetChatID == 0 || targetChatID != msgChatID {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            "⚠️ Requisição inválida.",
			ShowAlert:       true,
		})
		return
	}

	svc := h.getGroupsService()
	if svc == nil {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            "❌ Configuração não disponível no momento.",
			ShowAlert:       true,
		})
		return
	}

	if svc.Repository != nil {
		if _, err := svc.Repository.GetOrCreateGroupConfig(ctx, targetChatID); err != nil {
			h.logger.WarnContext(ctx, "failed to ensure group config in callback", "chat_id", targetChatID, "error", err)
		} else if h.knownUsers != nil {
			if err := h.knownUsers.ObserveGroupUser(ctx, groups.KnownUser{
				ChatID:      targetChatID,
				UserID:      actorID,
				DisplayName: observedName(cq.From),
				Username:    cq.From.Username,
				LastSeenAt:  time.Now().UTC(),
			}); err != nil {
				h.logger.WarnContext(ctx, "failed to observe user in callback", "chat_id", targetChatID, "error", err)
			}
		}
	}

	switch actionType {
	case "open":
		cfg, allowed, err := svc.CanConfigureUser(ctx, targetChatID, actorID)
		if err != nil || !allowed {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Somente administradores ou quem adicionou o bot pode alterar esta configuração.",
				ShowAlert:       true,
			})
			return
		}

		text := h.renderer.RenderGroupConfig(cfg, globalSwapHands(ctx, h.globalSettings, h.logger))
		buttons := makeGroupConfigButtons(cfg)
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: targetChatID},
			MessageID:   messageID,
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: buttons,
		})
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
		})

	case "rank":
		var targetRank groups.RankingSystem
		var rankName string
		switch actionArg {
		case "legacy":
			targetRank = groups.Legacy
			rankName = "Vitória"
		case "updated":
			targetRank = groups.Updated
			rankName = "Colocação"
		default:
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Sistema de ranking inválido.",
				ShowAlert:       true,
			})
			return
		}

		cfg, err := svc.SetRankingSystem(ctx, targetChatID, actorID, targetRank)
		if errors.Is(err, groups.ErrForbidden) {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Somente administradores ou quem adicionou o bot pode alterar esta configuração.",
				ShowAlert:       true,
			})
			return
		}
		if errors.Is(err, groups.ErrNeedsProductDecision) {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Não é possível alterar o sistema de ranking em um grupo com pontuações já acumuladas no sistema anterior.",
				ShowAlert:       true,
			})
			return
		}
		if err != nil {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "❌ Não foi possível alterar a configuração.",
				ShowAlert:       true,
			})
			return
		}

		text := h.renderer.RenderGroupConfig(cfg, globalSwapHands(ctx, h.globalSettings, h.logger))
		buttons := makeGroupConfigButtons(cfg)
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: targetChatID},
			MessageID:   messageID,
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: buttons,
		})
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            fmt.Sprintf("Sistema de ranking alterado para %s.", rankName),
		})

	case "swap":
		setting := groups.SwapHandsSetting(actionArg)
		if !setting.Valid() {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Opção inválida para a carta 🔀.",
				ShowAlert:       true,
			})
			return
		}

		cfg, err := svc.SetSwapHands(ctx, targetChatID, actorID, setting)
		if errors.Is(err, groups.ErrForbidden) {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "⚠️ Somente administradores ou quem adicionou o bot pode alterar esta configuração.",
				ShowAlert:       true,
			})
			return
		}
		if err != nil {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            "❌ Não foi possível alterar a configuração.",
				ShowAlert:       true,
			})
			return
		}

		globalOn := globalSwapHands(ctx, h.globalSettings, h.logger)
		text := h.renderer.RenderGroupConfig(cfg, globalOn)
		buttons := makeGroupConfigButtons(cfg)
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: targetChatID},
			MessageID:   messageID,
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: buttons,
		})
		effective := "desligada"
		if cfg.SwapHands.Resolve(globalOn) {
			effective = "ligada"
		}
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            fmt.Sprintf("Carta 🔀 %s nas próximas partidas deste grupo.", effective),
		})

	}
}

func (h *CallbackHandler) answerX1(ctx context.Context, cq *telego.CallbackQuery, text string, alert bool) {
	_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID,
		Text:            text,
		ShowAlert:       alert,
	})
}

// handleX1Enter joins the duel lobby for the user who pressed "Entrar".
// Callbacks already run in the chat queue, so the mutation is serialized with
// every other action in that group.
func (h *CallbackHandler) handleX1Enter(ctx context.Context, cq *telego.CallbackQuery, rawID string) {
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		h.answerX1(ctx, cq, "⚠️ Requisição inválida.", true)
		return
	}
	id := uno.GameID(rawID)
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, id)
	if err != nil || view.ChatID != chatID || view.Kind != game.KindX1 {
		h.answerX1(ctx, cq, "⚠️ Duelo não encontrado.", true)
		return
	}
	if view.Phase != uno.Lobby {
		h.answerX1(ctx, cq, "⚠️ O duelo já foi iniciado.", true)
		return
	}
	if len(view.Players) >= 2 {
		h.answerX1(ctx, cq, "⚠️ O duelo já tem 2 jogadores.", true)
		return
	}
	actor := game.Actor{PlayerID: uno.PlayerID(cq.From.ID), ChatID: chatID}
	// Button callbacks do not pass through the message/inline paths that feed
	// the renderer's name cache, so populate it from the callback identity.
	h.renderer.userCache.Put(actor.PlayerID, cq.From.FirstName, cq.From.Username)
	games, err := h.service.FindPlayerGames(ctx, actor)
	if err != nil || len(games) > 0 {
		h.answerX1(ctx, cq, "⚠️ Você já tem uma partida em andamento. Encerre-a antes de entrar em um duelo.", true)
		return
	}
	_ = h.service.ObservePlayer(ctx, actor, id, observedName(cq.From), cq.From.Username)
	outcome, err := h.service.Apply(ctx, actor, id, uno.Action{Type: uno.JoinGame, PlayerID: actor.PlayerID, Revision: view.Revision})
	if err != nil {
		h.answerX1(ctx, cq, "⚠️ Não foi possível entrar no duelo.", true)
		return
	}
	h.current.Set(actor.PlayerID, id)
	if len(outcome.View.Players) >= 2 {
		for _, p := range outcome.View.Players {
			h.current.Set(p.ID, id)
		}
	}
	h.refreshX1Challenge(ctx, cq, chatID, id, outcome.View)
	h.answerX1(ctx, cq, "✅ Você entrou no duelo!", false)
}

// handleX1Play starts the duel. Any member of the group may press the button;
// the engine still requires two registered players.
func (h *CallbackHandler) handleX1Play(ctx context.Context, cq *telego.CallbackQuery, rawID string) {
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		h.answerX1(ctx, cq, "⚠️ Requisição inválida.", true)
		return
	}
	id := uno.GameID(rawID)
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, id)
	if err != nil || view.ChatID != chatID || view.Kind != game.KindX1 || view.Phase != uno.Lobby {
		h.answerX1(ctx, cq, "⚠️ Duelo não encontrado.", true)
		return
	}
	if len(view.Players) < 2 {
		h.answerX1(ctx, cq, "⚠️ São necessários 2 jogadores.", true)
		return
	}
	outcome, err := startGame(ctx, h.service, h.bot, uno.PlayerID(cq.From.ID), chatID, id, view.Revision)
	if err != nil {
		h.answerX1(ctx, cq, "⚠️ Não foi possível iniciar o duelo.", true)
		return
	}
	names := make([]string, 0, len(outcome.View.Players))
	for _, p := range outcome.View.Players {
		names = append(names, p.Name)
		h.current.Set(p.ID, id)
	}
	editX1Message(ctx, h.bot, int64(chatID), cq.Message.GetMessageID(), renderX1Started(names))
	h.x1Tracker.Delete(id)
	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
	h.answerX1(ctx, cq, "✅ Duelo iniciado!", false)
}

func (h *CallbackHandler) refreshX1Challenge(ctx context.Context, cq *telego.CallbackQuery, chatID game.ChatID, id uno.GameID, view game.PublicGameView) {
	text, markup := renderX1Challenge(view)
	_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: int64(chatID)},
		MessageID:   cq.Message.GetMessageID(),
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: markup,
	})
}
