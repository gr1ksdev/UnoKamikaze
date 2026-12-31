package telegram

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/statscard"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// /stats is a silent alias of /ranking since 2026-12-29: one command shows
// the month table first and the caller's statistics folded below it, in a
// collapsible block with the card drawn in code. The alias stays out of
// every menu; typing it lands on the same message.

// rankingSubject owns a ranking message: the caller in /ranking (and
// /stats), whose statistics card folds under the table, and the winner
// in the post-match ranking, which carries no card. Either way the
// subject is who may press the trash button.
type rankingSubject struct {
	userID int64
	name   string
	// commandMessageID is the /ranking (or /stats) message that asked
	// for this ranking, so the trash button can delete it too. Zero
	// for the post-match ranking, which no command requested.
	commandMessageID int
}

// HandleRankingRead is the read-queue entry point for /ranking and its
// /stats alias, so drawing/uploading the card never blocks gameplay in the
// chat lane. It skips HandleMessage side effects (observing titles, names
// and the current game): ranking reads never touch game state.
func (h *CommandHandler) HandleRankingRead(ctx context.Context, msg *telego.Message) {
	if msg == nil || msg.From == nil || msg.From.IsBot || msg.SenderChat != nil || msg.IsTopicMessage {
		return
	}
	ctx = withReplyTo(ctx, msg.MessageID)
	subject := &rankingSubject{userID: msg.From.ID, name: observedName(*msg.From), commandMessageID: msg.MessageID}
	lang := h.languageFor(ctx, msg.From)
	if msg.Chat.Type == "group" || msg.Chat.Type == "supergroup" {
		h.handleRanking(ctx, msg.Chat.ID, lang, subject, msg.Chat.Title, true)
		return
	}
	h.handlePrivateRanking(ctx, msg.Chat.ID, subject, lang)
}

// fetchAvatarAsync starts the profile-photo download so its latency overlaps
// the database reads. The channel is buffered: an early return never leaks
// the goroutine. A nil channel means no fetcher is configured.
func (h *CommandHandler) fetchAvatarAsync(ctx context.Context, userID int64) chan []byte {
	if h.avatarFetcher == nil {
		return nil
	}
	ch := make(chan []byte, 1)
	go func() {
		fetchCtx, cancel := context.WithTimeout(ctx, avatarDownloadTimeout)
		defer cancel()
		data, err := h.avatarFetcher.Fetch(fetchCtx, userID)
		if err != nil {
			h.logger.DebugContext(ctx, "failed to fetch profile photo", "user_id", userID, "error", err)
			ch <- nil
			return
		}
		ch <- data
	}()
	return ch
}

func awaitAvatar(ch chan []byte) []byte {
	if ch == nil {
		return nil
	}
	return <-ch
}

// statsBlock is the collapsible "my statistics" section: rich HTML plus the
// card media (cached file_id when known, fresh upload otherwise).
type statsBlock struct {
	id    string
	lang  i18n.Lang
	stats ranking.MonthlyPlayerStats
	data  statscard.RankingCardData
	token string
}

func (b *statsBlock) html() string {
	return fmt.Sprintf("<details><summary><b>%s</b></summary><img src=\"tg://photo?id=%s\"/></details>",
		html.EscapeString(i18n.T(b.lang, i18n.MyStatsTitle)), b.id)
}

// text is the plain-text form for the fallback when rich is refused.
func (b *statsBlock) text() string {
	var sb strings.Builder
	sb.WriteString("<b>" + html.EscapeString(i18n.T(b.lang, i18n.MyStatsTitle)) + "</b>")
	for _, item := range b.data.Stats {
		fmt.Fprintf(&sb, "\n%s %s: <b>%s</b>", item.Icon,
			html.EscapeString(item.Label), html.EscapeString(item.Value))
	}
	return sb.String()
}

// media builds the rich-message media entry, reusing the cached file_id
// unless forceRender is set (stale-cache retry).
func (h *CommandHandler) statsMedia(ctx context.Context, b *statsBlock, forceRender bool) (telego.InputRichMessageMedia, bool, error) {
	photo := &telego.InputMediaPhoto{Type: "photo"}
	if !forceRender && h.statsCache != nil {
		if fileID, ok := h.statsCache.Get(b.token); ok {
			photo.Media = telego.InputFile{FileID: fileID}
			return telego.InputRichMessageMedia{ID: b.id, Media: photo}, true, nil
		}
	}
	rendered, err, _ := h.renderGroup.Do(b.token, func() (any, error) {
		return h.renderCard(b.data)
	})
	card, _ := rendered.([]byte)
	if err != nil || len(card) == 0 {
		return telego.InputRichMessageMedia{}, false, fmt.Errorf("render stats card: %w", err)
	}
	photo.Media = telego.InputFile{File: namedBytes{Reader: bytes.NewReader(card), name: "stats.jpg"}}
	return telego.InputRichMessageMedia{ID: b.id, Media: photo}, false, nil
}

// sendRankingRich sends one rich ranking message with its stats blocks.
// A stale cached file_id retries once with fresh uploads; a refused rich
// message falls back to plain text once, never duplicated. Successful
// uploads refresh the file_id cache for the next /ranking.
func (h *CommandHandler) sendRankingRich(ctx context.Context, chatID int64, richHTML, fallback string, blocks []*statsBlock, markup *telego.InlineKeyboardMarkup) {
	send := func(forceRender bool) (*telego.Message, bool, error) {
		media, usedCache := h.statsMediaList(ctx, chatID, blocks, forceRender)
		sendCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
		defer cancel()
		params := &telego.SendRichMessageParams{
			ChatID:          telego.ChatID{ID: chatID},
			RichMessage:     telego.InputRichMessage{HTML: richHTML, Media: media},
			ReplyParameters: replyParameters(ctx),
		}
		if markup != nil {
			params.ReplyMarkup = markup
		}
		message, err := h.bot.SendRichMessage(sendCtx, params)
		return message, usedCache, err
	}

	message, usedCache, err := send(false)
	if err != nil && usedCache {
		for _, b := range blocks {
			if h.statsCache != nil {
				h.statsCache.Delete(b.token)
			}
		}
		message, _, err = send(true)
	}
	if err == nil {
		h.cacheStatsFileIDs(message, blocks)
		return
	}
	h.logger.WarnContext(ctx, "ranking rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
	defer cancel()
	h.reply(fallbackCtx, chatID, fallback, markup)
}

// statsMediaList builds the media entries for the blocks, reusing cached
// file_ids unless forceRender is set.
func (h *CommandHandler) statsMediaList(ctx context.Context, chatID int64, blocks []*statsBlock, forceRender bool) ([]telego.InputRichMessageMedia, bool) {
	media := make([]telego.InputRichMessageMedia, 0, len(blocks))
	usedCache := false
	for _, b := range blocks {
		entry, cacheHit, err := h.statsMedia(ctx, b, forceRender)
		if err != nil {
			h.logger.WarnContext(ctx, "stats card render failed, sending ranking without it",
				"chat_id", chatID, "error", err)
			continue
		}
		usedCache = usedCache || cacheHit
		media = append(media, entry)
	}
	return media, usedCache
}

// cacheStatsFileIDs refreshes the file_id cache from a sent/edited rich
// message so the next /ranking (or a mode switch) skips the upload.
func (h *CommandHandler) cacheStatsFileIDs(message *telego.Message, blocks []*statsBlock) {
	if h.statsCache == nil {
		return
	}
	ids := richPhotoFileIDs(message)
	for i, b := range blocks {
		if i < len(ids) {
			h.statsCache.Put(b.token, ids[i])
		}
	}
}

// editRankingRich edits the private ranking message in place when the
// player switches between Colocação and Vitória: same message, new table
// and statistics block. A stale cached file_id retries once with a fresh
// upload; a refused rich edit falls back to editing the same message to
// plain text, never a new message.
func (h *CommandHandler) editRankingRich(ctx context.Context, chatID int64, messageID int, richHTML, fallback string, blocks []*statsBlock, markup *telego.InlineKeyboardMarkup) {
	edit := func(forceRender bool) (*telego.Message, bool, error) {
		media, usedCache := h.statsMediaList(ctx, chatID, blocks, forceRender)
		rich := telego.InputRichMessage{HTML: richHTML, Media: media}
		editCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
		defer cancel()
		message, err := h.bot.EditMessageText(editCtx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   messageID,
			RichMessage: &rich,
			ReplyMarkup: markup,
		})
		return message, usedCache, err
	}
	message, usedCache, err := edit(false)
	if err != nil && usedCache {
		for _, b := range blocks {
			if h.statsCache != nil {
				h.statsCache.Delete(b.token)
			}
		}
		message, _, err = edit(true)
	}
	if err == nil {
		h.cacheStatsFileIDs(message, blocks)
		return
	}
	h.logger.WarnContext(ctx, "ranking rich edit failed, falling back to text edit",
		"chat_id", chatID, "error", err.Error())
	editCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
	defer cancel()
	if _, err := h.bot.EditMessageText(editCtx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        fallback,
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	}); err != nil {
		h.logger.WarnContext(ctx, "ranking text edit failed", "chat_id", chatID, "error", err.Error())
	}
}

// rankingTrashButton is the icon-only trash button under every ranking
// message (Gabriel, 2026-12-29): pressing it deletes the ranking message
// and the command that requested it. Danger (red), like the back buttons.
// Owner and command message travel in the callback data, so no
// server-side state is needed.
func rankingTrashButton(subject *rankingSubject) telego.InlineKeyboardButton {
	var ownerID int64
	commandID := 0
	if subject != nil {
		ownerID = subject.userID
		commandID = subject.commandMessageID
	}
	return telego.InlineKeyboardButton{
		Text:         "🗑️",
		Style:        telego.ButtonStyleDanger,
		CallbackData: fmt.Sprintf("rankdel_%d_%d", ownerID, commandID),
	}
}

// rankingMarkup is the keyboard under a ranking message: the trash button
// alone in groups and after a match; in private, the Colocação/Vitória
// switch (when both systems have points) above the trash button. The
// command message id rides in the mode callbacks so switching modes keeps
// the trash button able to delete the original command.
func rankingMarkup(lang i18n.Lang, current groups.RankingSystem, showModes bool, subject *rankingSubject) *telego.InlineKeyboardMarkup {
	var rows [][]telego.InlineKeyboardButton
	if showModes {
		style := func(system groups.RankingSystem) string {
			if system == current {
				return telego.ButtonStyleSuccess
			}
			return telego.ButtonStylePrimary
		}
		commandID := 0
		if subject != nil {
			commandID = subject.commandMessageID
		}
		rows = append(rows, []telego.InlineKeyboardButton{
			{Text: i18n.T(lang, i18n.RankingPlacement), Style: style(groups.Updated), CallbackData: fmt.Sprintf("rank_updated_%d", commandID)},
			{Text: i18n.T(lang, i18n.RankingVictory), Style: style(groups.Legacy), CallbackData: fmt.Sprintf("rank_legacy_%d", commandID)},
		})
	}
	rows = append(rows, []telego.InlineKeyboardButton{rankingTrashButton(subject)})
	return &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// handleRankingModeCallback answers the Colocação/Vitória switch in the
// private ranking, editing the same message to the chosen system. The
// action carries the original command message id ("updated_42") so the
// trash button survives the edit; bare "updated" from older messages
// still works, it just cannot delete the command.
func (h *CallbackHandler) handleRankingModeCallback(ctx context.Context, cq *telego.CallbackQuery, action string) {
	answer := func() {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
	}
	if cq.Message == nil || h.cmd == nil || h.cmd.rankingService == nil {
		answer()
		return
	}
	chat := cq.Message.GetChat()
	if chat.Type == "group" || chat.Type == "supergroup" {
		answer()
		return
	}
	mode, commandID := action, 0
	if name, rawID, found := strings.Cut(action, "_"); found {
		mode = name
		commandID, _ = strconv.Atoi(rawID)
	}
	system := groups.Updated
	if mode == "legacy" {
		system = groups.Legacy
	}
	answer()
	lang := h.languageFor(ctx, &cq.From)
	subject := &rankingSubject{userID: cq.From.ID, name: observedName(cq.From), commandMessageID: commandID}
	h.cmd.editPrivateRanking(ctx, chat.ID, cq.Message.GetMessageID(), subject, lang, system)
}

// handleRankingDeleteCallback answers the trash button: it deletes the
// ranking message and, when there is one, the command that requested it.
// Only whoever requested the ranking (the winner, after a match) or a
// chat admin may delete; anyone else gets a toast and nothing changes.
// Deleting the user's command needs admin rights in groups, so that
// failure never blocks deleting the bot's own message.
func (h *CallbackHandler) handleRankingDeleteCallback(ctx context.Context, cq *telego.CallbackQuery, data string) {
	answer := func(text string, alert bool) {
		_ = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID, Text: text, ShowAlert: alert,
		})
	}
	if cq.Message == nil {
		answer("", false)
		return
	}
	ownerRaw, commandRaw, found := strings.Cut(strings.TrimPrefix(data, "rankdel_"), "_")
	ownerID, errOwner := strconv.ParseInt(ownerRaw, 10, 64)
	commandID, errCommand := strconv.Atoi(commandRaw)
	if !found || errOwner != nil || errCommand != nil {
		answer(i18n.T(langFrom(ctx), i18n.ErrInvalidRequest), true)
		return
	}
	chat := cq.Message.GetChat()
	if cq.From.ID != ownerID && !h.isChatAdmin(ctx, cq.From.ID, chat.ID) {
		answer(i18n.T(langFrom(ctx), i18n.RankingDeleteOnlyOwner), true)
		return
	}
	answer("", false)
	rankingID := cq.Message.GetMessageID()
	if commandID > 0 && commandID != rankingID {
		if err := h.bot.DeleteMessage(ctx, &telego.DeleteMessageParams{
			ChatID: telego.ChatID{ID: chat.ID}, MessageID: commandID,
		}); err != nil {
			h.logger.DebugContext(ctx, "could not delete ranking command message",
				"chat_id", chat.ID, "message_id", commandID, "error", err)
		}
	}
	if err := h.bot.DeleteMessage(ctx, &telego.DeleteMessageParams{
		ChatID: telego.ChatID{ID: chat.ID}, MessageID: rankingID,
	}); err != nil {
		h.logger.DebugContext(ctx, "could not delete ranking message",
			"chat_id", chat.ID, "message_id", rankingID, "error", err)
	}
}

// isBotOwner reports whether userID is the configured bot owner
// (OWNER_ID). The owner counts as a group administrator everywhere the
// bot checks for one, in any group, without granting any in-game power.
func isBotOwner(ownerID, userID int64) bool {
	return ownerID > 0 && userID == ownerID
}

// isChatAdmin asks Telegram whether the user administers the chat. The
// configured bot owner always counts as an administrator.
func (h *CallbackHandler) isChatAdmin(ctx context.Context, userID, chatID int64) bool {
	if isBotOwner(h.ownerID, userID) {
		return true
	}
	if h.bot == nil {
		return false
	}
	member, err := h.bot.GetChatMember(ctx, &telego.GetChatMemberParams{
		ChatID: telego.ChatID{ID: chatID},
		UserID: userID,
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

// richPhotoFileIDs extracts photo file_ids from a sent rich message, in
// block order, so the next /ranking can reuse them.
func richPhotoFileIDs(message *telego.Message) []string {
	if message == nil || message.RichMessage == nil {
		return nil
	}
	var ids []string
	for _, block := range message.RichMessage.Blocks {
		if photo, ok := block.(*telego.RichBlockPhoto); ok && len(photo.Photo) > 0 {
			ids = append(ids, photo.Photo[len(photo.Photo)-1].FileID)
		}
	}
	return ids
}

// buildStatsBlock assembles the card data for one subject and system.
// displayScore is the month total shown in the table above the card,
// imports included, so the card never contradicts the table; the
// per-game statistics still come from real games only.
func buildStatsBlock(id string, lang i18n.Lang, subject *rankingSubject, subtitle string, rank int,
	stats ranking.MonthlyPlayerStats, displayScore ranking.Units, avatar []byte) *statsBlock {
	modeKey := i18n.RankingPlacementName
	if stats.System == groups.Legacy {
		modeKey = i18n.RankingVictoryName
	}
	data := statscard.RankingCardData{
		Name:     subject.name,
		Subtitle: subtitle,
		Badge:    i18n.T(lang, i18n.CardBadge, i18n.T(lang, modeKey)),
		Victory:  stats.System == groups.Legacy,
		// The template plate already carries the Portuguese badge;
		// only other languages need it covered and redrawn.
		BadgeInTemplate: lang == i18n.PT,
		Rank:            rank,
		Avatar:          avatar,
		Stats:           rankingStatItems(lang, stats, displayScore),
	}
	return &statsBlock{
		id: id, lang: lang, stats: stats, data: data,
		token: statscard.RankingCardToken(data),
	}
}

// rankingStatItems formats the seven card boxes for the system: Colocação
// rewards consistency (points per game, average position), Vitória only
// cares about escaping last place (not-last %, best streak).
func rankingStatItems(lang i18n.Lang, stats ranking.MonthlyPlayerStats, displayScore ranking.Units) [7]statscard.RankingStat {
	sep := ","
	if lang == i18n.EN {
		sep = "."
	}
	oneDecimal := func(v float64) string {
		text := strconv.FormatFloat(v, 'f', 1, 64)
		return strings.Replace(text, ".", sep, 1)
	}
	games := float64(stats.Games)
	pointsPerGame, avgPosition, notLast := 0.0, 0.0, 0.0
	if stats.Games > 0 {
		// Real games only: imported points have no games behind them,
		// so dividing the table total would invent a pace.
		pointsPerGame = float64(stats.Score) / 100 / games
		avgPosition = float64(stats.PositionSum) / games
		notLast = float64(stats.Games-stats.LastPlaces) * 100 / games
	}
	items := [7]statscard.RankingStat{
		{Icon: "⭐", Value: rankingPoints(lang, stats.System, displayScore), Label: i18n.T(lang, i18n.CardPointsMonth)},
		{Icon: "🎮", Value: strconv.FormatInt(stats.Games, 10), Label: i18n.T(lang, i18n.CardGames)},
		{Icon: "🏆", Value: strconv.FormatInt(stats.Wins, 10), Label: i18n.T(lang, i18n.CardWins)},
		{},
		{},
		{Icon: "🔥", Value: strconv.FormatInt(stats.CurrentStreak, 10), Label: i18n.T(lang, i18n.CardCurrentStreak)},
		{Icon: "🎖️", Value: strconv.FormatInt(stats.LastPlaces, 10) + "x", Label: i18n.T(lang, i18n.CardLastPlace)},
	}
	if stats.System == groups.Legacy {
		items[3] = statscard.RankingStat{Icon: "%", Value: strconv.FormatFloat(notLast, 'f', 0, 64) + "%", Label: i18n.T(lang, i18n.CardNotLast)}
		items[4] = statscard.RankingStat{Icon: "🔥", Value: strconv.FormatInt(stats.BestStreak, 10), Label: i18n.T(lang, i18n.CardBestStreak)}
	} else {
		items[3] = statscard.RankingStat{Icon: "📈", Value: oneDecimal(pointsPerGame), Label: i18n.T(lang, i18n.CardPointsPerGame)}
		items[4] = statscard.RankingStat{Icon: "👥", Value: oneDecimal(avgPosition), Label: i18n.T(lang, i18n.CardAvgPosition)}
	}
	return items
}

// ordinal renders a ranking position in the user's language: 2º, 2nd, 2-е.
func ordinal(lang i18n.Lang, n int) string {
	switch lang {
	case i18n.EN:
		suffix := "th"
		if n%100 < 11 || n%100 > 13 {
			switch n % 10 {
			case 1:
				suffix = "st"
			case 2:
				suffix = "nd"
			case 3:
				suffix = "rd"
			}
		}
		return strconv.Itoa(n) + suffix
	case i18n.RU:
		return strconv.Itoa(n) + "-е"
	default:
		return strconv.Itoa(n) + "º"
	}
}

// groupStatsSubtitle is "2º lugar · Amigos do Uno" — position, the dot,
// the group name, no "Grupo:" label (Gabriel, 2026-12-29) — dropping the
// parts that are unknown (unranked subject, missing group title after a
// match). The medal beside it is the template art, not an emoji.
func groupStatsSubtitle(lang i18n.Lang, rank int, groupTitle string) string {
	var parts []string
	if rank > 0 {
		parts = append(parts, i18n.T(lang, i18n.CardPlace, ordinal(lang, rank)))
	}
	if title := strings.TrimSpace(groupTitle); title != "" {
		parts = append(parts, title)
	}
	return strings.Join(parts, " · ")
}

// isChatAdmin asks Telegram whether the user administers the chat. The
// configured bot owner always counts as an administrator.
func (h *CommandHandler) isChatAdmin(ctx context.Context, userID uno.PlayerID, chatID game.ChatID) bool {
	if isBotOwner(h.ownerID, int64(userID)) {
		return true
	}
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
