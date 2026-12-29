package telegram

import (
	"context"
	"fmt"
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

const rankingMessageLimit = 4000 // UTF-16 units after HTML entity parsing; below 4096.

func rankingName(name string, id int64) string {
	if name == "" {
		name = strconv.FormatInt(id, 10)
	}
	return html.EscapeString(name)
}

// localizedMonthName renders the ranking month in the user's language.
// MonthStart is the source of truth; MonthName (Portuguese, from the
// ranking service) is only a fallback for fixtures without a date.
func localizedMonthName(lang i18n.Lang, monthName string, monthStart time.Time) string {
	if !monthStart.IsZero() {
		return i18n.MonthName(lang, int(monthStart.Month()))
	}
	for m := 1; m <= 12; m++ {
		if strings.EqualFold(monthName, i18n.MonthName(i18n.PT, m)) {
			return i18n.MonthName(lang, m)
		}
	}
	return monthName
}

// formatScoreLang is ranking.FormatScore with the decimal separator and
// unit of the user's language (English uses a dot).
func formatScoreLang(lang i18n.Lang, system groups.RankingSystem, score ranking.Units) string {
	text := ranking.FormatScore(system, score)
	if lang == i18n.EN {
		text = strings.Replace(text, ",", ".", 1)
	}
	if lang == i18n.RU {
		text = strings.Replace(text, "pts", "очк.", 1)
		text = strings.Replace(text, "1 pt", "1 очк.", 1)
	}
	return text
}

func messageUnits(text string) int {
	n := 0
	for _, r := range html.UnescapeString(text) {
		n += utf16.RuneLen(r)
	}
	return n
}

// RenderGroupRanking is shared by /ranking and post-commit notifications.
// The repository resolves ties; visual positions are always unique and sequential.
func RenderGroupRanking(group ranking.GroupRanking) string {
	return RenderGroupRankingLang(i18n.PT, group)
}

func RenderGroupRankingLang(lang i18n.Lang, group ranking.GroupRanking) string {
	return renderGroupRankingLang(lang, group, 0)
}

// renderGroupRankingLang is the plain-text fallback of the rich table.
// The highlighted player's line goes bold, same as the rich table.
func renderGroupRankingLang(lang i18n.Lang, group ranking.GroupRanking, highlightUserID int64) string {
	title := i18n.T(lang, i18n.RankingGroupTitle)
	if month := localizedMonthName(lang, group.MonthName, group.MonthStart); month != "" {
		title += " · " + month
	}
	title += "\n\n"
	if group.Total == 0 {
		return title + i18n.T(lang, i18n.RankingEmptyMonth)
	}
	text := title
	shown := 0
	for i, entry := range group.Entries {
		line := fmt.Sprintf("%s %s · %s", placementLabel(i+1), rankingName(entry.DisplayName, entry.UserID), formatScoreLang(lang, group.System, entry.Score))
		if highlightUserID != 0 && entry.UserID == highlightUserID {
			line = "<b>" + line + "</b>"
		}
		candidate := text
		if shown > 0 {
			candidate += "\n"
		}
		candidate += line
		suffix := ""
		if remaining := group.Total - int64(i+1); remaining > 0 {
			suffix = rankingRemainingLang(lang, remaining)
		}
		if messageUnits(candidate+suffix) > rankingMessageLimit {
			break
		}
		text = candidate
		shown++
	}
	if remaining := group.Total - int64(shown); remaining > 0 {
		text += rankingRemainingLang(lang, remaining)
	}
	return text
}

func rankingRemainingLang(lang i18n.Lang, n int64) string {
	if n == 1 {
		return "\n\n" + i18n.T(lang, i18n.RankingMorePlayer) + "."
	}
	return "\n\n" + i18n.T(lang, i18n.RankingMorePlayers, strconv.FormatInt(n, 10)) + "."
}

func (b *Bot) SetRankingService(service *ranking.Service) {
	b.cmdHandler.rankingService = service
}

// handleRanking sends the month table. The subject's statistics card
// folds below it only when includeCard is set — that is, only when the
// user asked with /ranking (or its /stats alias). The ranking shown when
// a match ends is the table alone: nobody requested a card there
// (Gabriel, 2026-12-29). The subject still owns the trash button either
// way: the caller for the command, the winner after a match. The
// subject's own row is highlighted in the table either way, so whoever
// asked (or just won) finds themselves at a glance.
func (h *CommandHandler) handleRanking(ctx context.Context, chatID int64, lang i18n.Lang, subject *rankingSubject, groupTitle string, includeCard bool) {
	var highlightUserID int64
	if subject != nil {
		highlightUserID = subject.userID
	}
	var avatarCh chan []byte
	if includeCard && subject != nil {
		avatarCh = h.fetchAvatarAsync(ctx, subject.userID)
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	group, err := h.rankingService.ListGroupRanking(readCtx, chatID)
	cancel()
	if err != nil {
		sendCtx, cancelSend := context.WithTimeout(ctx, 10*time.Second)
		defer cancelSend()
		h.logger.WarnContext(ctx, "failed to read group ranking", "chat_id", chatID, "error", err)
		h.reply(sendCtx, chatID, i18n.T(lang, i18n.RankingErrorGroup), rankingMarkup(lang, groups.Updated, false, subject))
		return
	}
	var blocks []*statsBlock
	fallback := renderGroupRankingLang(lang, group, highlightUserID)
	if includeCard && subject != nil {
		statsCtx, cancelStats := context.WithTimeout(ctx, 10*time.Second)
		stats, statsErr := h.rankingService.ReadMonthlyPlayerStats(statsCtx, chatID, subject.userID, group.System)
		cancelStats()
		if statsErr != nil {
			h.logger.WarnContext(ctx, "failed to read monthly stats", "chat_id", chatID, "user_id", subject.userID, "error", statsErr)
		} else {
			rank := 0
			displayScore := stats.Score
			for i, entry := range group.Entries {
				if entry.UserID == subject.userID {
					rank = i + 1
					// The table total, imports included: the card
					// must show the same points as the table.
					displayScore = entry.Score
					break
				}
			}
			block := buildStatsBlock("stats", lang, subject,
				groupStatsSubtitle(lang, rank, groupTitle), rank, stats, displayScore, awaitAvatar(avatarCh))
			blocks = append(blocks, block)
			fallback += "\n\n" + block.text()
		}
	}
	richHTML := renderGroupRankingRich(lang, group, highlightUserID)
	for _, b := range blocks {
		richHTML += b.html()
	}
	h.sendRankingRich(ctx, chatID, richHTML, fallback, blocks, rankingMarkup(lang, group.System, false, subject))
}

// RenderUserMonthlyRankings formats the user's monthly points per group for private chat.
func RenderUserMonthlyRankings(rankings ranking.UserMonthlyRankings) string {
	return RenderUserMonthlyRankingsLang(i18n.PT, rankings)
}

func RenderUserMonthlyRankingsLang(lang i18n.Lang, rankings ranking.UserMonthlyRankings) string {
	return renderUserMonthlyRankings(lang, rankings, nil)
}

// RenderUserMonthlyRankingsLangMode renders only one system's section:
// the private ranking shows one mode at a time, switched by button.
func RenderUserMonthlyRankingsLangMode(lang i18n.Lang, rankings ranking.UserMonthlyRankings, system groups.RankingSystem) string {
	return renderUserMonthlyRankings(lang, rankings, &system)
}

func renderUserMonthlyRankings(lang i18n.Lang, rankings ranking.UserMonthlyRankings, only *groups.RankingSystem) string {
	title := i18n.T(lang, i18n.RankingYourTitle)
	if month := localizedMonthName(lang, rankings.MonthName, rankings.MonthStart); month != "" {
		title += " · " + month
	}
	title += "\n\n"

	hasUpdated := rankings.Updated != nil && len(rankings.Updated.Entries) > 0 &&
		(only == nil || *only == groups.Updated)
	hasLegacy := rankings.Legacy != nil && len(rankings.Legacy.Entries) > 0 &&
		(only == nil || *only == groups.Legacy)

	if !hasUpdated && !hasLegacy {
		return title + i18n.T(lang, i18n.RankingEmptyPrivate)
	}

	text := title

	renderSection := func(sec *ranking.UserMonthlyRankingSection, secHeader string, isFirst bool) {
		if sec == nil || len(sec.Entries) == 0 {
			return
		}
		prefix := ""
		if !isFirst {
			prefix = "\n\n"
		}
		header := prefix + secHeader + "\n"
		totalLine := "\n\n" + i18n.T(lang, i18n.RankingTotal) + " · " + formatScoreLang(lang, sec.System, sec.TotalScore)

		lines := make([]string, len(sec.Entries))
		for i, entry := range sec.Entries {
			lines[i] = fmt.Sprintf("• %s · %s", rankingGroupNameLang(lang, entry.GroupName, entry.ChatID), formatScoreLang(lang, sec.System, entry.ScoreUnits))
		}

		bestK := -1
		for k := len(lines); k >= 0; k-- {
			var body string
			if k > 0 {
				body = strings.Join(lines[:k], "\n")
			}
			omitted := len(lines) - k
			var suffix string
			if omitted > 0 {
				if k > 0 {
					suffix = privateRankingRemainingLang(lang, omitted)
				} else {
					suffix = strings.TrimPrefix(privateRankingRemainingLang(lang, omitted), "\n")
				}
			}
			candidate := text + header + body + suffix + totalLine
			if messageUnits(candidate) <= rankingMessageLimit {
				bestK = k
				break
			}
		}

		if bestK >= 0 {
			var body string
			if bestK > 0 {
				body = strings.Join(lines[:bestK], "\n")
			}
			omitted := len(lines) - bestK
			var suffix string
			if omitted > 0 {
				if bestK > 0 {
					suffix = privateRankingRemainingLang(lang, omitted)
				} else {
					suffix = strings.TrimPrefix(privateRankingRemainingLang(lang, omitted), "\n")
				}
			}
			text += header + body + suffix + totalLine
		}
	}

	first := true
	if hasUpdated {
		renderSection(rankings.Updated, i18n.T(lang, i18n.RankingPlacement), first)
		first = false
	}
	if hasLegacy {
		renderSection(rankings.Legacy, i18n.T(lang, i18n.RankingVictory), first)
	}

	return text
}

func rankingGroupName(name string, id int64) string {
	return rankingGroupNameLang(i18n.PT, name, id)
}

func rankingGroupNameLang(lang i18n.Lang, name string, id int64) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = i18n.T(lang, i18n.RankingGroupFallback, strconv.FormatInt(id, 10))
	}
	return html.EscapeString(name)
}

func privateRankingRemainingLang(lang i18n.Lang, n int) string {
	if n == 1 {
		return "\n• " + i18n.T(lang, i18n.RankingMoreGroup) + "."
	}
	return "\n• " + i18n.T(lang, i18n.RankingMoreGroups, strconv.Itoa(n)) + "."
}

// handlePrivateRanking sends the user's monthly ranking for ONE system:
// its table with the statistics card folded below it. When the player has
// points in both systems, buttons switch between Colocação and Vitória by
// editing the same message; the default is the system they played more
// this month (Colocação on a tie). One normal rich message, no draft.
func (h *CommandHandler) handlePrivateRanking(ctx context.Context, chatID int64, subject *rankingSubject, lang i18n.Lang) {
	rankings, ok := h.readPrivateRankings(ctx, chatID, subject, lang)
	if !ok {
		return
	}
	system, blocks := h.privateRankingView(ctx, subject, lang, rankings, nil)
	richHTML, fallback, ordered, markup := privateRankingMessage(lang, rankings, system, blocks, subject)
	h.sendRankingRich(ctx, chatID, richHTML, fallback, ordered, markup)
}

// editPrivateRanking re-renders the private ranking message for the chosen
// system, editing it in place (mode switch button).
func (h *CommandHandler) editPrivateRanking(ctx context.Context, chatID int64, messageID int, subject *rankingSubject, lang i18n.Lang, system groups.RankingSystem) {
	rankings, ok := h.readPrivateRankings(ctx, chatID, subject, lang)
	if !ok {
		return
	}
	_, blocks := h.privateRankingView(ctx, subject, lang, rankings, &system)
	richHTML, fallback, ordered, markup := privateRankingMessage(lang, rankings, system, blocks, subject)
	h.editRankingRich(ctx, chatID, messageID, richHTML, fallback, ordered, markup)
}

func (h *CommandHandler) readPrivateRankings(ctx context.Context, chatID int64, subject *rankingSubject, lang i18n.Lang) (ranking.UserMonthlyRankings, bool) {
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	rankings, err := h.rankingService.ListUserMonthlyRankings(readCtx, subject.userID)
	cancel()
	if err != nil {
		sendCtx, cancelSend := context.WithTimeout(ctx, 10*time.Second)
		defer cancelSend()
		h.logger.WarnContext(ctx, "failed to read private monthly ranking", "chat_id", chatID, "user_id", subject.userID, "error", err)
		h.reply(sendCtx, chatID, i18n.T(lang, i18n.RankingErrorPrivate), rankingMarkup(lang, groups.Updated, false, subject))
		return rankings, false
	}
	return rankings, true
}

// privateRankingView picks the system to show and builds its statistics
// block. With forced == nil both systems' game counts are read to pick the
// default; only the shown system's card is built, and its file_id cache
// makes switching back upload-free.
func (h *CommandHandler) privateRankingView(ctx context.Context, subject *rankingSubject, lang i18n.Lang,
	rankings ranking.UserMonthlyRankings, forced *groups.RankingSystem) (groups.RankingSystem, map[groups.RankingSystem]*statsBlock) {
	sections := map[groups.RankingSystem]*ranking.UserMonthlyRankingSection{}
	for _, sec := range []*ranking.UserMonthlyRankingSection{rankings.Updated, rankings.Legacy} {
		if sec != nil && len(sec.Entries) > 0 {
			sections[sec.System] = sec
		}
	}
	stats := map[groups.RankingSystem]ranking.MonthlyPlayerStats{}
	readStats := func(system groups.RankingSystem) {
		statsCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		got, err := h.rankingService.ReadMonthlyPlayerStats(statsCtx, 0, subject.userID, system)
		cancel()
		if err != nil {
			h.logger.WarnContext(ctx, "failed to read monthly stats", "user_id", subject.userID, "error", err)
			return
		}
		stats[system] = got
	}
	system := groups.Updated
	if forced != nil {
		system = *forced
		if _, ok := sections[system]; ok {
			readStats(system)
		}
	} else {
		for sys := range sections {
			readStats(sys)
		}
		system = defaultRankingSystem(sections, stats)
	}
	blocks := map[groups.RankingSystem]*statsBlock{}
	sec, hasSection := sections[system]
	got, hasStats := stats[system]
	if hasSection && hasStats {
		subtitle := i18n.T(lang, i18n.CardAllGroups)
		if month := localizedMonthName(lang, rankings.MonthName, rankings.MonthStart); month != "" {
			subtitle = month + " · " + subtitle
		}
		avatar := awaitAvatar(h.fetchAvatarAsync(ctx, subject.userID))
		// Card points = the table total, imports included.
		blocks[system] = buildStatsBlock("stats", lang, subject, subtitle, 0, got, sec.TotalScore, avatar)
	}
	return system, blocks
}

// defaultRankingSystem is the system the player played more this month;
// ties (including no games at all, e.g. import-only) go to Colocação,
// then to whichever system has points.
func defaultRankingSystem(sections map[groups.RankingSystem]*ranking.UserMonthlyRankingSection,
	stats map[groups.RankingSystem]ranking.MonthlyPlayerStats) groups.RankingSystem {
	_, hasUpdated := sections[groups.Updated]
	_, hasLegacy := sections[groups.Legacy]
	switch {
	case hasUpdated && hasLegacy:
		if stats[groups.Legacy].Games > stats[groups.Updated].Games {
			return groups.Legacy
		}
		return groups.Updated
	case hasLegacy:
		return groups.Legacy
	default:
		return groups.Updated
	}
}

// privateRankingMessage assembles the rich body, plain-text fallback, card
// blocks and mode-switch buttons for one system of the private ranking.
func privateRankingMessage(lang i18n.Lang, rankings ranking.UserMonthlyRankings, system groups.RankingSystem,
	blocks map[groups.RankingSystem]*statsBlock, subject *rankingSubject) (string, string, []*statsBlock, *telego.InlineKeyboardMarkup) {
	fallback := RenderUserMonthlyRankingsLangMode(lang, rankings, system)
	var ordered []*statsBlock
	if b := blocks[system]; b != nil {
		ordered = append(ordered, b)
		fallback += "\n\n" + b.text()
	}
	showModes := rankings.Updated != nil && len(rankings.Updated.Entries) > 0 &&
		rankings.Legacy != nil && len(rankings.Legacy.Entries) > 0
	markup := rankingMarkup(lang, system, showModes, subject)
	return rankingRichBody(lang, rankings, system, blocks), fallback, ordered, markup
}

func (h *CommandHandler) gameMarkup(lang i18n.Lang, view game.PublicGameView) *telego.InlineKeyboardMarkup {
	return makeGameButtons(lang, view)
}
