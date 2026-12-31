package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
	"github.com/gr1ksdev/UnoKamikaze/internal/statscard"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/gr1ksdev/UnoKamikaze/internal/x1"
	"github.com/mymmrac/telego"
	"golang.org/x/sync/singleflight"
)

type replyToKey struct{}

// withReplyTo records the command message a response should be attached to.
// It lives in the context so handlers never need a shared mutable field.
func withReplyTo(ctx context.Context, messageID int) context.Context {
	if messageID <= 0 {
		return ctx
	}
	return context.WithValue(ctx, replyToKey{}, messageID)
}

func replyToFrom(ctx context.Context) int {
	id, _ := ctx.Value(replyToKey{}).(int)
	return id
}

func replyParameters(ctx context.Context) *telego.ReplyParameters {
	if id := replyToFrom(ctx); id > 0 {
		return &telego.ReplyParameters{MessageID: id, AllowSendingWithoutReply: true}
	}
	return nil
}

type CommandHandler struct {
	rankingService *ranking.Service
	rankingImports rankingimport.Repository
	avatarFetcher  AvatarFetcher
	statsCache     *statsCardCache
	renderGroup    singleflight.Group
	renderCard     func(statscard.RankingCardData) ([]byte, error)
	current        *currentGameTracker
	x1Repo         x1.Repository
	x1Tracker      *x1Tracker
	knownUsers     groups.UserRepository
	languages      LanguageStore
	langCache      *sync.Map
	seenLangs      *seenLanguages
	observedCache  *observedUserCache
	ensuredChats   sync.Map
	finalize       func(context.Context, game.Outcome) func()
	groupConfigs   groups.Repository
	globalSettings groups.GlobalRepository
	ownerID        int64
	groupsService  *groups.Service
	bot            BotAPI
	service        *game.Service
	renderer       *Renderer
	tokens         *TokenStore
	botUsername    string
	logger         *slog.Logger
}

func (h *CommandHandler) SetGroupsService(s *groups.Service) {
	h.groupsService = s
}

func (h *CommandHandler) getGroupsService() *groups.Service {
	if h.groupsService != nil {
		return h.groupsService
	}
	if h.groupConfigs != nil {
		return &groups.Service{
			Repository: h.groupConfigs,
			Global:     h.globalSettings,
			LookupMembership: func(ctx context.Context, chatID, userID int64) (groups.Membership, error) {
				return lookupMembershipAPI(ctx, h.bot, chatID, userID)
			},
			OwnerID: h.ownerID,
		}
	}
	return nil
}

func NewCommandHandler(
	bot BotAPI,
	service *game.Service,
	renderer *Renderer,
	tokens *TokenStore,
	botUsername string,
	logger *slog.Logger,
) *CommandHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &CommandHandler{
		bot:           bot,
		service:       service,
		renderer:      renderer,
		tokens:        tokens,
		botUsername:   strings.ToLower(botUsername),
		logger:        logger,
		langCache:     &sync.Map{},
		seenLangs:     newSeenLanguages(),
		statsCache:    newStatsCardCache(statsCacheLimit),
		renderCard:    statscard.RenderRankingCard,
		observedCache: newObservedUserCache(0),
	}
}

func stringPtr(s string) *string {
	return &s
}

func makeGameButtons(lang i18n.Lang, view game.PublicGameView) *telego.InlineKeyboardMarkup {
	if view.GameID == "" || view.Closed || view.Phase == uno.Finished {
		return nil
	}
	if view.Phase == uno.Lobby {
		// In the lobby there are no cards to show yet: the button starts the
		// game instead of opening an empty hand.
		return &telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{{
				{Text: i18n.T(lang, i18n.BtnStartGame), CallbackData: "start_" + string(view.GameID)},
			}},
		}
	}
	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{
					Text: i18n.T(lang, i18n.BtnYourCards),
					// An empty inline query keeps the chat input free of any
					// internal identifier; the bot resolves the game itself.
					SwitchInlineQueryCurrentChat: stringPtr(""),
				},
			},
		},
	}
}

func makeGroupConfigButtons(lang i18n.Lang, config groups.Config) *telego.InlineKeyboardMarkup {
	legacyStyle, updatedStyle := telego.ButtonStyleDanger, telego.ButtonStyleDanger
	if config.RankingSystem == groups.Updated {
		updatedStyle = telego.ButtonStyleSuccess
	} else {
		legacyStyle = telego.ButtonStyleSuccess
	}
	swapStyle := func(setting groups.SwapHandsSetting) string {
		current := config.SwapHands
		if !current.Valid() {
			current = groups.SwapInherit
		}
		if current == setting {
			return telego.ButtonStyleSuccess
		}
		return telego.ButtonStyleDanger
	}

	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{
					Text:         i18n.T(lang, i18n.RankingVictoryName),
					Style:        legacyStyle,
					CallbackData: fmt.Sprintf("cfg_rank_legacy_%d", config.ChatID),
				},
				{
					Text:         i18n.T(lang, i18n.RankingPlacementName),
					Style:        updatedStyle,
					CallbackData: fmt.Sprintf("cfg_rank_updated_%d", config.ChatID),
				},
			},
			{
				{
					Text:         i18n.T(lang, i18n.BtnSwapInherit),
					Style:        swapStyle(groups.SwapInherit),
					CallbackData: fmt.Sprintf("cfg_swap_inherit_%d", config.ChatID),
				},
				{
					Text:         i18n.T(lang, i18n.BtnSwapOn),
					Style:        swapStyle(groups.SwapOn),
					CallbackData: fmt.Sprintf("cfg_swap_on_%d", config.ChatID),
				},
				{
					Text:         i18n.T(lang, i18n.BtnSwapOff),
					Style:        swapStyle(groups.SwapOff),
					CallbackData: fmt.Sprintf("cfg_swap_off_%d", config.ChatID),
				},
			},
		},
	}
}

func makeGlobalSwapButtons(lang i18n.Lang, globalOn bool) *telego.InlineKeyboardMarkup {
	onStyle, offStyle := telego.ButtonStyleDanger, telego.ButtonStyleDanger
	if globalOn {
		onStyle = telego.ButtonStyleSuccess
	} else {
		offStyle = telego.ButtonStyleSuccess
	}
	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{{
			{Text: i18n.T(lang, i18n.BtnGlobalSwapOn), Style: onStyle, CallbackData: "gswap_on"},
			{Text: i18n.T(lang, i18n.BtnGlobalSwapOff), Style: offStyle, CallbackData: "gswap_off"},
		}},
	}
}

// globalSwapHands reads the bot-wide default, falling back to on (the
// original behaviour) when persistence is unavailable.
func globalSwapHands(ctx context.Context, repo groups.GlobalRepository, logger *slog.Logger) bool {
	if repo == nil {
		return true
	}
	enabled, err := repo.GetGlobalSwapHands(ctx)
	if err != nil {
		if logger != nil {
			logger.WarnContext(ctx, "failed to load global swap hands setting; defaulting to on", "error", err)
		}
		return true
	}
	return enabled
}

func makeGroupWelcomeButtons(lang i18n.Lang, chatID int64) *telego.InlineKeyboardMarkup {
	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{
					Text:         i18n.T(lang, i18n.BtnConfigure),
					CallbackData: fmt.Sprintf("cfg_open_%d", chatID),
				},
			},
		},
	}
}

func (h *CommandHandler) reply(ctx context.Context, chatID int64, text string, markup *telego.InlineKeyboardMarkup) {
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: chatID},
		Text:      text,
		ParseMode: "HTML",
	}
	params.ReplyParameters = replyParameters(ctx)
	if markup != nil {
		params.ReplyMarkup = markup
	}
	_, err := h.bot.SendMessage(ctx, params)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to send reply message", "chat_id", chatID, "error", err.Error())
	}
}

func (h *CommandHandler) HandleMessage(ctx context.Context, msg *telego.Message) {
	if msg == nil {
		return
	}
	ctx = withReplyTo(ctx, msg.MessageID)

	isGroup := msg.Chat.Type == "group" || msg.Chat.Type == "supergroup"
	// Group upgraded to supergroup: Telegram sends a service message in
	// the old group (migrate_to_chat_id) and one in the new supergroup
	// (migrate_from_chat_id). Move the group's data and active game to
	// the new id instead of treating the old group as abandoned. This
	// must run before observing users, which would create a fresh config
	// row under the new id and shadow the migrated one.
	if isGroup && (msg.MigrateToChatID != 0 || msg.MigrateFromChatID != 0) {
		if msg.MigrateToChatID != 0 {
			h.handleChatMigration(ctx, msg.Chat.ID, msg.MigrateToChatID)
		}
		if msg.MigrateFromChatID != 0 {
			h.handleChatMigration(ctx, msg.MigrateFromChatID, msg.Chat.ID)
		}
		return
	}
	// Update user in presentation cache and persistent group directory if From is available
	if msg.From != nil {
		h.renderer.userCache.Put(uno.PlayerID(msg.From.ID), msg.From.FirstName, msg.From.Username)
		if isGroup && msg.SenderChat == nil && !msg.IsTopicMessage {
			observeGroupUserWithCache(ctx, h.groupConfigs, h.knownUsers, h.observedCache, &h.ensuredChats, msg.Chat.ID, msg.From)
		}
	}
	if isGroup && msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.SenderChat == nil && !msg.IsTopicMessage {
		observeGroupUserWithCache(ctx, h.groupConfigs, h.knownUsers, h.observedCache, &h.ensuredChats, msg.Chat.ID, msg.ReplyToMessage.From)
	}
	if msg.Text == "" {
		return
	}

	cmdName, fields, ok := parseMessageCommand(msg, h.botUsername)
	if !ok {
		return
	}
	// The actor's language drives every reply this command triggers,
	// group messages included (see the group rule in language.go).
	ctx = withLanguage(ctx, h.languageFor(ctx, msg.From))

	// Check sender identity
	if msg.From == nil || msg.From.IsBot {
		return
	}
	if msg.SenderChat != nil {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrIdentifiableUser), nil)
		return
	}

	// A message thread can exist outside forums; only IsTopicMessage identifies a topic.
	if msg.IsTopicMessage {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrForumTopic), nil)
		return
	}

	actorID := uno.PlayerID(msg.From.ID)
	chatID := game.ChatID(msg.Chat.ID)

	// Private chats follow the user's language: saved choice first,
	// then the Telegram language_code, English by default.
	if !isGroup {
		// /start is a Telegram convention and stays universal in private.
		if cmdName == "start" {
			h.handlePrivateStart(ctx, msg)
			return
		}
		id, ok := resolveCommand(cmdName)
		if !ok {
			return
		}
		switch id {
		case cmdHelp:
			h.handleHelp(ctx, msg.Chat.ID, langFrom(ctx))
		case cmdRanking, cmdStats:
			h.handlePrivateRanking(ctx, msg.Chat.ID,
				&rankingSubject{userID: int64(actorID), name: observedName(*msg.From), commandMessageID: msg.MessageID}, langFrom(ctx))
		case cmdX1Hist:
			h.handleX1History(ctx, msg.Chat.ID, int64(actorID), observedName(*msg.From))
		case cmdSwap:
			h.handleSwapGlobal(ctx, msg, fields)
		default:
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.GroupOnlyWarning, commandName(cmdHelp)), nil)
		}
		return
	}

	if isGroup && msg.Chat.Title != "" {
		if svc := h.getGroupsService(); svc != nil {
			_ = svc.ObserveGroupTitle(ctx, int64(chatID), msg.Chat.Title)
		}
	}

	// Observed names stay in RAM during gameplay and are flushed at closure.
	if summary, err := h.service.FindChatGame(ctx, chatID); err == nil {
		_ = h.service.ObservePlayer(ctx, game.Actor{PlayerID: actorID, ChatID: chatID}, summary.GameID, observedName(*msg.From), msg.From.Username)
		// The inline menu resolves the game from here: this is the group the
		// player is acting in.
		h.current.Set(actorID, summary.GameID)
	}
	// /start true is the Telegram deep link used when the bot is added to a
	// group. It is protocol traffic, not a user command, so it is universal.
	if cmdName == "start" && len(fields) > 1 && fields[1] == "true" {
		h.reply(ctx, int64(msg.Chat.ID), i18n.T(langFrom(ctx), i18n.BotAdded,
			commandName(cmdNew), commandName(cmdHelp)), nil)
		return
	}

	// Debug commands are intentionally outside the language table: /dar is
	// always /dar, and the stub is a no-op in production builds.
	if h.handleDebugCommand(ctx, msg, cmdName, fields) {
		return
	}

	id, ok := resolveCommand(cmdName)
	if !ok {
		// Unknown commands are ignored silently; Telegram only advertises the
		// English spellings registered in the command menu.
		return
	}

	switch id {
	case cmdRanking, cmdStats:
		h.handleRanking(ctx, msg.Chat.ID, langFrom(ctx),
			&rankingSubject{userID: int64(actorID), name: observedName(*msg.From), commandMessageID: msg.MessageID}, msg.Chat.Title, true)
	case cmdNew:
		h.handleNovoObserved(ctx, actorID, chatID, msg.Chat.Title, msg.From)
	case cmdX1New:
		h.handleX1New(ctx, msg, actorID, chatID)
	case cmdX1Hist:
		h.handleX1History(ctx, msg.Chat.ID, int64(actorID), observedName(*msg.From))
	case cmdClose, cmdOpen:
		h.handleRoomLock(ctx, actorID, chatID, id == cmdClose)
	case cmdSkip:
		h.handlePular(ctx, actorID, chatID)
	case cmdKick:
		h.handleExpulsar(ctx, msg)
	case cmdJoin:
		h.handleEntrar(ctx, actorID, chatID)
	case cmdStart:
		h.handleIniciar(ctx, actorID, chatID)
	case cmdKill:
		h.handleCancelar(ctx, actorID, chatID)
	case cmdLeave:
		h.handleSair(ctx, actorID, chatID)
	case cmdState:
		h.handleEstado(ctx, chatID)
	case cmdReset:
		h.HandleReset(ctx, msg, nil)
	case cmdConfig:
		h.handleConfig(ctx, msg)
	case cmdImportRanking:
		h.handleImportRanking(ctx, msg)
	case cmdHelp:
		h.handleHelp(ctx, int64(msg.Chat.ID), langFrom(ctx))
	}
}

// Group commands must explicitly target this bot; private commands may omit it.
func parseMessageCommand(msg *telego.Message, botUsername string) (string, []string, bool) {
	if msg == nil {
		return "", nil, false
	}
	if msg.Chat.Type == "group" || msg.Chat.Type == "supergroup" {
		fields := strings.Fields(msg.Text)
		if len(fields) == 0 || botUsername == "" {
			return "", nil, false
		}
		command, username, addressed := strings.Cut(fields[0], "@")
		if !strings.HasPrefix(command, "/") || !addressed || !strings.EqualFold(username, botUsername) {
			return "", nil, false
		}
	}
	return parseBotCommand(msg.Text, botUsername)
}

func parseBotCommand(text, botUsername string) (string, []string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", nil, false
	}
	fields := strings.Fields(text)
	if len(fields) == 0 || len(fields[0]) < 2 {
		return "", nil, false
	}
	cmdParts := strings.SplitN(fields[0][1:], "@", 2)
	if len(cmdParts) == 2 && botUsername != "" && !strings.EqualFold(cmdParts[1], botUsername) {
		return "", nil, false
	}
	return strings.ToLower(cmdParts[0]), fields, true
}

// HandleReset runs through the dispatcher's independent recovery lane in
// production. resetExecution invalidates queued work only after authorization.
