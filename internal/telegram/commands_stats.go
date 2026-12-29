package telegram

import (
	"bytes"
	"context"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/statscard"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
	"time"
)

const (
	// Network work in /stats gets its own budget so an expired chat-task
	// deadline can never turn a failed photo into a failed fallback as well.
	statsSendTimeout     = 10 * time.Second
	statsFallbackTimeout = 5 * time.Second

	// Stages faster than this are not worth a log line.
	statsSlowThreshold = 200 * time.Millisecond
)

// logSlow emits a warning only when a /stats stage exceeded the threshold.
func shortID(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func (h *CommandHandler) logSlow(ctx context.Context, stage string, started time.Time, attrs ...any) {
	elapsed := time.Since(started)
	if elapsed < statsSlowThreshold {
		return
	}
	fields := append([]any{"stage", stage, "duration_ms", elapsed.Milliseconds()}, attrs...)
	h.logger.WarnContext(ctx, "slow stats stage", fields...)
}

// statsContext drops the parent deadline (which may already be close to
// expiring) while keeping its values, and gives the operation a fresh budget.
func statsContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

func (h *CommandHandler) replyStats(ctx context.Context, chatID int64, text string) {
	sendCtx, cancel := statsContext(ctx, statsFallbackTimeout)
	defer cancel()
	h.reply(sendCtx, chatID, text, nil)
}

// HandleStats is the read-only entry point used by the dedicated read queue.
// It intentionally skips the side effects of HandleMessage (observing group
// titles, player names and the current game) so it never touches game state.
func (h *CommandHandler) HandleStats(ctx context.Context, msg *telego.Message) {
	if msg == nil || msg.From == nil || msg.From.IsBot || msg.SenderChat != nil || msg.IsTopicMessage {
		return
	}
	ctx = withReplyTo(ctx, msg.MessageID)
	actorID := uno.PlayerID(msg.From.ID)
	if msg.Chat.Type == "group" || msg.Chat.Type == "supergroup" {
		chatID := game.ChatID(msg.Chat.ID)
		h.handleStats(ctx, msg.Chat.ID, chatID, actorID, msg.Chat.Title, msg.From.FirstName, h.languageFor(ctx, msg.From))
		return
	}
	h.handleStats(ctx, msg.Chat.ID, 0, actorID, "", msg.From.FirstName, h.languageFor(ctx, msg.From))
}

// handleStats sends the player's stats card as a photo. targetChatID is where
// the message goes; statsChatID is the aggregation scope (zero in private).
func (h *CommandHandler) handleStats(ctx context.Context, targetChatID int64, statsChatID game.ChatID, actorID uno.PlayerID, scope, displayName string, lang i18n.Lang) {
	if h.rankingService == nil {
		h.replyStats(ctx, targetChatID, i18n.T(lang, i18n.StatsUnavailable))
		return
	}

	// Both the loading notice and the card quote the /stats command.
	reply := replyParameters(ctx)

	// The first card can take a few seconds (avatar download + upload). Post
	// immediate feedback and remove it once the real photo or fallback lands.
	loadingCtx, cancelLoading := statsContext(ctx, statsFallbackTimeout)
	loading, err := h.bot.SendMessage(loadingCtx, &telego.SendMessageParams{
		ChatID:          telego.ChatID{ID: targetChatID},
		Text:            i18n.T(lang, i18n.StatsLoading),
		ReplyParameters: reply,
	})
	cancelLoading()
	if err == nil && loading != nil && loading.MessageID != 0 {
		defer func() {
			deleteCtx, cancelDelete := statsContext(ctx, statsFallbackTimeout)
			defer cancelDelete()
			_ = h.bot.DeleteMessage(deleteCtx, &telego.DeleteMessageParams{
				ChatID:    telego.ChatID{ID: targetChatID},
				MessageID: loading.MessageID,
			})
		}()
	}

	totalStart := time.Now()
	defer h.logSlow(ctx, "total", totalStart, "chat_id", targetChatID, "user_id", actorID)

	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Start the avatar work before the database reads so the network latency
	// overlaps. The buffered channel keeps the goroutine from leaking even if
	// a database error makes us return early.
	type avatarResult struct {
		data []byte
		err  error
	}
	var avatarCh chan avatarResult
	if h.avatarFetcher != nil {
		avatarCh = make(chan avatarResult, 1)
		fetchCtx, cancelFetch := context.WithTimeout(ctx, avatarDownloadTimeout)
		go func() {
			defer cancelFetch()
			fetchStart := time.Now()
			data, err := h.avatarFetcher.Fetch(fetchCtx, int64(actorID))
			h.logSlow(fetchCtx, "avatar_fetch", fetchStart, "user_id", actorID)
			avatarCh <- avatarResult{data: data, err: err}
		}()
	}

	statsStart := time.Now()
	stats, err := h.rankingService.ReadPlayerStats(readCtx, int64(statsChatID), int64(actorID))
	h.logSlow(ctx, "db.stats", statsStart, "chat_id", statsChatID, "user_id", actorID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to read player stats", "chat_id", statsChatID, "user_id", actorID, "error", err)
		h.replyStats(ctx, targetChatID, i18n.T(lang, i18n.StatsError))
		return
	}
	if scope != "" {
		rankStart := time.Now()
		group, rankErr := h.rankingService.ListGroupRanking(readCtx, int64(statsChatID))
		h.logSlow(ctx, "db.ranking", rankStart, "chat_id", statsChatID, "user_id", actorID)
		if rankErr == nil {
			for i, entry := range group.Entries {
				if entry.UserID == int64(actorID) {
					stats.Rank = i + 1
					stats.Total = int(group.Total)
					break
				}
			}
		}
	}

	if displayName == "" {
		displayName = h.renderer.userCache.GetRawName(actorID)
	}
	var avatar []byte
	if avatarCh != nil {
		waitStart := time.Now()
		result := <-avatarCh
		h.logSlow(ctx, "avatar_wait", waitStart, "user_id", actorID)
		if result.err != nil {
			h.logger.WarnContext(ctx, "failed to fetch profile photo", "user_id", actorID, "error", result.err)
		} else {
			avatar = result.data
		}
	}

	data := statscard.Data{
		Name:       displayName,
		Games:      stats.Games,
		Wins:       stats.Wins,
		HasHistory: stats.HasHistory(),
		Avatar:     avatar,
	}
	token := statscard.Token(data)
	caption := h.renderer.RenderStatsCaption(lang, stats, scope)

	// A hit reuses the file_id Telegram returned on the first upload: no
	// rendering, no re-upload. The caption is always rebuilt from fresh data.
	cacheHit := false
	if h.statsCache != nil {
		if fileID, ok := h.statsCache.Get(token); ok {
			cacheHit = true
			h.logger.InfoContext(ctx, "stats cache hit", "token", shortID(token), "chat_id", targetChatID)
			params := &telego.SendPhotoParams{
				ChatID:          telego.ChatID{ID: targetChatID},
				Photo:           telego.InputFile{FileID: fileID},
				Caption:         caption,
				ParseMode:       "HTML",
				ReplyParameters: reply,
			}
			sendCtx, cancelSend := statsContext(ctx, statsSendTimeout)
			sendStart := time.Now()
			_, err := h.bot.SendPhoto(sendCtx, params)
			h.logSlow(ctx, "send_photo", sendStart, "chat_id", targetChatID, "cache_hit", true)
			cancelSend()
			if err == nil {
				return
			} else {
				h.logger.DebugContext(ctx, "cached stats photo failed; re-rendering", "error", err)
				h.statsCache.Delete(token)
			}
		}
	}
	if !cacheHit {
		h.logger.InfoContext(ctx, "stats cache miss", "token", shortID(token), "chat_id", targetChatID)
	}

	renderStart := time.Now()
	// Concurrent /stats for the same token share one render.
	rendered, err, _ := h.renderGroup.Do(token, func() (any, error) {
		return h.renderCard(data)
	})
	h.logSlow(ctx, "render", renderStart, "user_id", actorID)
	card, _ := rendered.([]byte)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to render stats card", "chat_id", targetChatID, "error", err)
		h.replyStats(ctx, targetChatID, h.renderer.RenderPlayerStats(lang, stats, scope))
		return
	}
	params := &telego.SendPhotoParams{
		ChatID:          telego.ChatID{ID: targetChatID},
		Photo:           telego.InputFile{File: namedBytes{Reader: bytes.NewReader(card), name: "stats.jpg"}},
		Caption:         caption,
		ParseMode:       "HTML",
		ReplyParameters: reply,
	}
	sendCtx, cancelSend := statsContext(ctx, statsSendTimeout)
	sendStart := time.Now()
	message, err := h.bot.SendPhoto(sendCtx, params)
	h.logSlow(ctx, "send_photo", sendStart, "chat_id", targetChatID, "cache_hit", false)
	cancelSend()
	if err != nil {
		h.logger.WarnContext(ctx, "failed to send stats photo", "chat_id", targetChatID, "error", err)
		h.replyStats(ctx, targetChatID, h.renderer.RenderPlayerStats(lang, stats, scope))
		return
	}
	if h.statsCache != nil {
		if fileID := largestPhotoID(message); fileID != "" {
			h.logger.InfoContext(ctx, "stats cache stored", "token", shortID(token), "file_id", shortID(fileID))
			h.statsCache.Put(token, fileID)
		} else {
			h.logger.WarnContext(ctx, "sendPhoto response had no file_id; next /stats will re-render", "token", shortID(token))
		}
	}
}

// largestPhotoID returns the highest-resolution photo of a sendPhoto reply.
func largestPhotoID(message *telego.Message) string {
	if message == nil || len(message.Photo) == 0 {
		return ""
	}
	return message.Photo[len(message.Photo)-1].FileID
}

// isChatAdmin asks Telegram whether the user administers the chat.
func (h *CommandHandler) isChatAdmin(ctx context.Context, userID uno.PlayerID, chatID game.ChatID) bool {
	if h.bot == nil {
		return false
	}
	member, err := h.bot.GetChatMember(ctx, &telego.GetChatMemberParams{
		ChatID: telego.ChatID{ID: int64(chatID)},
		UserID: int64(userID),
	})
	if err != nil || member == nil {
		return false
	}
	switch member.MemberStatus() {
	case telego.MemberStatusCreator, telego.MemberStatusAdministrator:
		return true
	}
	return false
}
