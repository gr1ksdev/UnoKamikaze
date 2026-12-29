package telegram

import (
	"context"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
	"time"
)

func (h *CommandHandler) handleX1New(ctx context.Context, msg *telego.Message, actorID uno.PlayerID, chatID game.ChatID) {
	if msg == nil || msg.From == nil {
		return
	}
	games, err := h.service.FindPlayerGames(ctx, game.Actor{PlayerID: actorID})
	if err != nil {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrX1Check), nil)
		return
	}
	if len(games) > 0 {
		h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrAlreadyInGameDuel), nil)
		return
	}
	config := groups.Defaults(int64(chatID))
	if h.groupConfigs != nil {
		loaded, loadErr := h.groupConfigs.GetOrCreateGroupConfig(ctx, int64(chatID))
		if loadErr != nil {
			h.logger.Warn("failed to load group config; using defaults", "chat_id", chatID, "error", loadErr)
		} else {
			config = loaded
		}
	}
	observeGroupUserWithCache(ctx, h.groupConfigs, h.knownUsers, h.observedCache, &h.ensuredChats, int64(chatID), msg.From)
	req := game.CreateRequest{
		GroupConfig: config.Snapshot(),
		ChatName:    msg.Chat.Title,
		Rules:       h.rulesForGroup(ctx, config),
		Kind:        game.KindX1,
	}
	actor := game.Actor{PlayerID: actorID, ChatID: chatID}
	outcome, err := h.service.Create(ctx, actor, req)
	if err != nil {
		if errors.Is(err, game.ErrChatOccupied) {
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrGameOpenGroup), nil)
		} else {
			h.reply(ctx, msg.Chat.ID, i18n.T(langFrom(ctx), i18n.ErrOpenDuel), nil)
		}
		return
	}
	id := outcome.View.GameID
	// The lobby starts empty: both duelists enter by pressing "Entrar".
	view := outcome.View
	text, markup := renderX1Challenge(langFrom(ctx), view)
	sendCtx, cancel := context.WithTimeout(ctx, x1SendTimeout)
	sent, err := h.bot.SendMessage(sendCtx, &telego.SendMessageParams{
		ChatID:          telego.ChatID{ID: msg.Chat.ID},
		Text:            text,
		ParseMode:       telego.ModeHTML,
		ReplyParameters: replyParameters(ctx),
		ReplyMarkup:     markup,
	})
	cancel()
	if err != nil {
		h.logger.WarnContext(ctx, "failed to send duel challenge", "game_id", id, "error", err)
		return
	}
	messageID := 0
	if sent != nil {
		messageID = sent.MessageID
	}
	h.x1Tracker.Set(id, msg.Chat.ID, messageID)
	go h.expireX1(id, actorID, chatID, messageID)
}

// expireX1 cancels an unanswered challenge. No result is produced because the
// game never started, so no duel points are awarded.
func (h *CommandHandler) expireX1(id uno.GameID, creatorID uno.PlayerID, chatID game.ChatID, messageID int) {
	ctx, cancel := context.WithTimeout(context.Background(), x1ChallengeTimeout+x1SendTimeout)
	defer cancel()
	timer := time.NewTimer(x1ChallengeTimeout)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return
	}
	view, err := h.service.PublicView(ctx, id)
	if err != nil || view.Kind != game.KindX1 || view.Phase != uno.Lobby || len(view.Players) >= 2 {
		return
	}
	actor := game.Actor{PlayerID: creatorID, ChatID: chatID}
	if _, err := h.service.Apply(ctx, actor, id, uno.Action{Type: uno.CancelGame, PlayerID: creatorID, Revision: view.Revision}); err != nil {
		return
	}
	h.tokens.InvalidateGame(id)
	h.x1Tracker.Delete(id)
	text := renderX1Expired(h.languageForID(ctx, int64(creatorID)))
	if messageID > 0 {
		editX1Message(ctx, h.bot, int64(chatID), messageID, text)
	}
}

// handleX1History sends the player's global head-to-head history as a rich
// message, independent of the group where each duel happened.
func (h *CommandHandler) handleX1History(ctx context.Context, chatID int64, userID int64, name string) {
	if h.x1Repo == nil {
		h.reply(ctx, chatID, i18n.T(langFrom(ctx), i18n.X1HistoryUnavailable), nil)
		return
	}
	opponents, err := h.x1Repo.ListOpponents(ctx, userID)
	if err != nil {
		h.reply(ctx, chatID, i18n.T(langFrom(ctx), i18n.ErrX1History), nil)
		return
	}
	if err := sendX1Rich(ctx, h.bot, chatID, renderX1HistoryRich(langFrom(ctx), name, opponents), renderX1History(langFrom(ctx), name, opponents), replyParameters(ctx)); err != nil {
		h.logger.WarnContext(ctx, "failed to send duel history", "user_id", userID, "error", err)
	}
}

// handleBotRemoved erases a group's data after the bot is removed from it:
// the active game is discarded without recording a result, group-scoped
// rows are deleted, and in-memory traces are dropped. Global player
// history is preserved by the cleanup's construction. It runs in the
// chat's lane (the dispatcher routes my_chat_member there), so commands
// queued before the removal finish first and the cache tombstone stops
// anything later from recreating the group. Failures are logged, never
// propagated: update processing must not stall on cleanup.
