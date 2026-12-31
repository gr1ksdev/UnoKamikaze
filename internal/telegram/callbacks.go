package telegram

import (
	"context"
	"errors"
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
	cmd            *CommandHandler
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
	seenLangs      *seenLanguages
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
		bot:       bot,
		service:   service,
		renderer:  renderer,
		tokens:    tokens,
		logger:    logger,
		langCache: &sync.Map{},
		seenLangs: newSeenLanguages(),
	}
}

func (h *CallbackHandler) HandleCallback(ctx context.Context, cq *telego.CallbackQuery) {
	if cq == nil {
		return
	}

	// The button presser's language drives every answer and edit.
	ctx = withLanguage(ctx, h.languageFor(ctx, &cq.From))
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
	case strings.HasPrefix(data, "rankdel_"):
		h.handleRankingDeleteCallback(ctx, cq, data)
	case strings.HasPrefix(data, "rank_"):
		h.handleRankingModeCallback(ctx, cq, strings.TrimPrefix(data, "rank_"))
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
		answer(i18n.T(langFrom(ctx), i18n.ErrInvalidRequest), true)
		return
	}
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, uno.GameID(gameID))
	if err != nil || view.ChatID != chatID {
		answer(i18n.T(langFrom(ctx), i18n.ErrGameNotFound), true)
		return
	}
	if view.Phase != uno.Lobby {
		answer(i18n.T(langFrom(ctx), i18n.ErrGameAlreadyStarted), true)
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
		answer(i18n.T(langFrom(ctx), i18n.OnlyJoinedCanStart, commandName(cmdJoin)), true)
		return
	}
	if len(view.Players) < 2 {
		answer(i18n.T(langFrom(ctx), i18n.NeedTwoPlayers), true)
		return
	}

	outcome, err := startGame(ctx, h.service, h.bot, uno.PlayerID(cq.From.ID), chatID, view.GameID, view.Revision)
	if err != nil {
		switch {
		case errors.Is(err, game.ErrForbidden):
			answer(i18n.T(langFrom(ctx), i18n.OnlyJoinedCanStart, commandName(cmdJoin)), true)
		case errors.Is(err, uno.ErrStaleRevision):
			answer(i18n.T(langFrom(ctx), i18n.GameChanged), true)
		default:
			answer(i18n.T(langFrom(ctx), i18n.ErrStartGame), true)
		}
		return
	}

	// The lobby message becomes a short receipt with no button at all.
	if cq.Message != nil {
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: int64(chatID)},
			MessageID:   cq.Message.GetMessageID(),
			Text:        i18n.T(langFrom(ctx), i18n.GameStartedTitle),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{}},
		})
	}
	// The actual game flow goes in a new message, exactly like /start.
	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
	answer(i18n.T(langFrom(ctx), i18n.GameStartedToast), false)
}

// handleRefreshState re-renders a game message on demand.
func (h *CallbackHandler) handleRefreshState(ctx context.Context, cq *telego.CallbackQuery, gameID uno.GameID) {
	view, err := h.service.PublicView(ctx, gameID)
	if err != nil {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            i18n.T(langFrom(ctx), i18n.ErrGameNotFound),
		})
		return
	}

	var text string
	if view.Phase == uno.Lobby {
		text = h.renderer.RenderLobby(langFrom(ctx), view)
	} else {
		text = h.renderer.RenderPublicState(langFrom(ctx), view)
	}

	if cq.Message != nil {
		markup := makeGameButtons(langFrom(ctx), view)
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
		Text:            i18n.T(langFrom(ctx), i18n.StateUpdated),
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
		answer(i18n.T(langFrom(ctx), i18n.OnlyOwnerGlobal), true)
		return
	}
	if h.globalSettings == nil {
		answer(i18n.T(langFrom(ctx), i18n.ErrGlobalConfigUnavailable), true)
		return
	}
	var target bool
	switch data {
	case "gswap_on":
		target = true
	case "gswap_off":
		target = false
	default:
		answer(i18n.T(langFrom(ctx), i18n.ErrInvalidRequest), true)
		return
	}
	globalOn, err := h.globalSettings.SetGlobalSwapHands(ctx, target)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to set global swap hands", "error", err)
		answer(i18n.T(langFrom(ctx), i18n.ErrChangeGlobal), true)
		return
	}
	_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chat.ID},
		MessageID:   cq.Message.GetMessageID(),
		Text:        RenderGlobalSwapConfig(langFrom(ctx), globalOn),
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: makeGlobalSwapButtons(langFrom(ctx), globalOn),
	})
	answer(i18n.T(langFrom(ctx), i18n.SwapGlobalToast, swapStateWord(langFrom(ctx), globalOn)), false)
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
			Text:            i18n.T(langFrom(ctx), i18n.ErrInvalidRequest),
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
				Text:            i18n.T(langFrom(ctx), i18n.ErrInvalidRequest),
				ShowAlert:       true,
			})
			return
		}
		chatIDStr = parts[2]
	case "rank", "rankok", "rankno", "lang", "swap":
		if len(parts) != 4 {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            i18n.T(langFrom(ctx), i18n.ErrInvalidRequest),
				ShowAlert:       true,
			})
			return
		}
		actionArg = parts[2]
		chatIDStr = parts[3]
	default:
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            i18n.T(langFrom(ctx), i18n.ErrInvalidRequest),
			ShowAlert:       true,
		})
		return
	}

	targetChatID, err := strconv.ParseInt(chatIDStr, 10, 64)
	if err != nil || targetChatID == 0 || targetChatID != msgChatID {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            i18n.T(langFrom(ctx), i18n.ErrInvalidRequest),
			ShowAlert:       true,
		})
		return
	}

	svc := h.getGroupsService()
	if svc == nil {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            i18n.T(langFrom(ctx), i18n.ErrConfigUnavailable),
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
				Text:            i18n.T(langFrom(ctx), i18n.OnlyAdminsConfig),
				ShowAlert:       true,
			})
			return
		}

		text := h.renderer.RenderGroupConfig(langFrom(ctx), cfg, globalSwapHands(ctx, h.globalSettings, h.logger))
		buttons := makeGroupConfigButtons(langFrom(ctx), cfg)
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

	case "rank", "rankok", "rankno":
		lang := langFrom(ctx)
		var targetRank groups.RankingSystem
		var rankName string
		switch actionArg {
		case "legacy":
			targetRank = groups.Legacy
			rankName = i18n.T(lang, i18n.RankingVictoryName)
		case "updated":
			targetRank = groups.Updated
			rankName = i18n.T(lang, i18n.RankingPlacementName)
		default:
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            i18n.T(lang, i18n.RankingSystemInvalid),
				ShowAlert:       true,
			})
			return
		}
		answer := func(text string, alert bool) {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID, Text: text, ShowAlert: alert,
			})
		}
		edit := func(text string, buttons *telego.InlineKeyboardMarkup) {
			_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID: telego.ChatID{ID: targetChatID}, MessageID: messageID,
				Text: text, ParseMode: telego.ModeHTML, ReplyMarkup: buttons,
			})
		}
		showConfig := func(cfg groups.Config) {
			edit(h.renderer.RenderGroupConfig(lang, cfg, globalSwapHands(ctx, h.globalSettings, h.logger)),
				makeGroupConfigButtons(lang, cfg))
		}

		// Switching systems always asks for confirmation first, in both
		// directions and whether or not the group already has scores:
		// "rank" only opens the confirmation, "rankok" applies the switch
		// and "rankno" returns to the settings untouched. Authorization is
		// re-checked on every step.
		if actionType == "rankok" {
			cfg, err := svc.SetRankingSystem(ctx, targetChatID, actorID, targetRank)
			if errors.Is(err, groups.ErrForbidden) {
				answer(i18n.T(lang, i18n.OnlyAdminsConfig), true)
				return
			}
			if err != nil {
				answer(i18n.T(lang, i18n.ErrChangeConfig), true)
				return
			}
			showConfig(cfg)
			answer(i18n.T(lang, i18n.RankingSystemChanged, rankName), false)
			return
		}

		cfg, allowed, err := svc.CanConfigureUser(ctx, targetChatID, actorID)
		if err != nil || !allowed {
			answer(i18n.T(lang, i18n.OnlyAdminsConfig), true)
			return
		}
		if actionType == "rankno" || cfg.RankingSystem == targetRank {
			showConfig(cfg)
			if actionType == "rankno" {
				answer(i18n.T(lang, i18n.RankingSwitchCancelled), false)
			} else {
				answer("", false)
			}
			return
		}

		fromName := i18n.T(lang, i18n.RankingPlacementName)
		if cfg.RankingSystem == groups.Legacy {
			fromName = i18n.T(lang, i18n.RankingVictoryName)
		}
		edit(i18n.T(lang, i18n.RankingSwitchConfirm, fromName, rankName, fromName),
			&telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{
				{{
					Text:         i18n.T(lang, i18n.BtnConfirmRankingSwitch),
					Style:        telego.ButtonStyleSuccess,
					CallbackData: "cfg_rankok_" + actionArg + "_" + chatIDStr,
				}},
				{{
					Text:         i18n.T(lang, i18n.BtnCancelRankingSwitch),
					Style:        telego.ButtonStyleDanger,
					CallbackData: "cfg_rankno_" + actionArg + "_" + chatIDStr,
				}},
			}})
		answer("", false)

	case "swap":
		setting := groups.SwapHandsSetting(actionArg)
		if !setting.Valid() {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            i18n.T(langFrom(ctx), i18n.SwapOptionInvalid),
				ShowAlert:       true,
			})
			return
		}

		cfg, err := svc.SetSwapHands(ctx, targetChatID, actorID, setting)
		if errors.Is(err, groups.ErrForbidden) {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            i18n.T(langFrom(ctx), i18n.OnlyAdminsConfig),
				ShowAlert:       true,
			})
			return
		}
		if err != nil {
			_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: cq.ID,
				Text:            i18n.T(langFrom(ctx), i18n.ErrChangeConfig),
				ShowAlert:       true,
			})
			return
		}

		globalOn := globalSwapHands(ctx, h.globalSettings, h.logger)
		text := h.renderer.RenderGroupConfig(langFrom(ctx), cfg, globalOn)
		buttons := makeGroupConfigButtons(langFrom(ctx), cfg)
		_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: targetChatID},
			MessageID:   messageID,
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: buttons,
		})
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID,
			Text:            i18n.T(langFrom(ctx), i18n.SwapNextGames, swapStateWord(langFrom(ctx), cfg.SwapHands.Resolve(globalOn))),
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
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrInvalidRequest), true)
		return
	}
	id := uno.GameID(rawID)
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, id)
	if err != nil || view.ChatID != chatID || view.Kind != game.KindX1 {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrDuelNotFound), true)
		return
	}
	if view.Phase != uno.Lobby {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrDuelStarted), true)
		return
	}
	if len(view.Players) >= 2 {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrDuelFull), true)
		return
	}
	actor := game.Actor{PlayerID: uno.PlayerID(cq.From.ID), ChatID: chatID}
	// Button callbacks do not pass through the message/inline paths that feed
	// the renderer's name cache, so populate it from the callback identity.
	h.renderer.userCache.Put(actor.PlayerID, cq.From.FirstName, cq.From.Username)
	games, err := h.service.FindPlayerGames(ctx, actor)
	if err != nil || len(games) > 0 {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrAlreadyInGameJoinDuel), true)
		return
	}
	_ = h.service.ObservePlayer(ctx, actor, id, observedName(cq.From), cq.From.Username)
	outcome, err := h.service.Apply(ctx, actor, id, uno.Action{Type: uno.JoinGame, PlayerID: actor.PlayerID, Revision: view.Revision})
	if err != nil {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrJoinDuel), true)
		return
	}
	h.current.Set(actor.PlayerID, id)
	if len(outcome.View.Players) >= 2 {
		for _, p := range outcome.View.Players {
			h.current.Set(p.ID, id)
		}
	}
	h.refreshX1Challenge(ctx, cq, chatID, id, outcome.View)
	h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.JoinedDuel), false)
}

// handleX1Play starts the duel. Any member of the group may press the button;
// the engine still requires two registered players.
func (h *CallbackHandler) handleX1Play(ctx context.Context, cq *telego.CallbackQuery, rawID string) {
	if cq == nil || cq.Message == nil || cq.From.ID <= 0 {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrInvalidRequest), true)
		return
	}
	id := uno.GameID(rawID)
	chatID := game.ChatID(cq.Message.GetChat().ID)
	view, err := h.service.PublicView(ctx, id)
	if err != nil || view.ChatID != chatID || view.Kind != game.KindX1 || view.Phase != uno.Lobby {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrDuelNotFound), true)
		return
	}
	if len(view.Players) < 2 {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrDuelNeedTwo), true)
		return
	}
	outcome, err := startGame(ctx, h.service, h.bot, uno.PlayerID(cq.From.ID), chatID, id, view.Revision)
	if err != nil {
		h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.ErrStartDuel), true)
		return
	}
	names := make([]string, 0, len(outcome.View.Players))
	for _, p := range outcome.View.Players {
		names = append(names, p.Name)
		h.current.Set(p.ID, id)
	}
	editX1Message(ctx, h.bot, int64(chatID), cq.Message.GetMessageID(), renderX1Started(langFrom(ctx), names))
	h.x1Tracker.Delete(id)
	sendStartFlow(ctx, h.bot, h.renderer, chatID, outcome.View)
	h.answerX1(ctx, cq, i18n.T(langFrom(ctx), i18n.DuelStartedToast), false)
}

func (h *CallbackHandler) refreshX1Challenge(ctx context.Context, cq *telego.CallbackQuery, chatID game.ChatID, id uno.GameID, view game.PublicGameView) {
	text, markup := renderX1Challenge(langFrom(ctx), view)
	_, _ = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: int64(chatID)},
		MessageID:   cq.Message.GetMessageID(),
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: markup,
	})
}
