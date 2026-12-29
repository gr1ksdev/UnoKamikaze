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

// handleRanking sends the month table with the subject's statistics folded
// below it. The subject is the caller for /ranking (and its /stats alias)
// and the winner for the ranking shown when a match ends.
func (h *CommandHandler) handleRanking(ctx context.Context, chatID int64, lang i18n.Lang, subject *rankingSubject, groupTitle string) {
	var avatarCh chan []byte
	if subject != nil {
		avatarCh = h.fetchAvatarAsync(ctx, subject.userID)
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	group, err := h.rankingService.ListGroupRanking(readCtx, chatID)
	cancel()
	if err != nil {
		sendCtx, cancelSend := context.WithTimeout(ctx, 10*time.Second)
		defer cancelSend()
		h.logger.WarnContext(ctx, "failed to read group ranking", "chat_id", chatID, "error", err)
		h.reply(sendCtx, chatID, i18n.T(lang, i18n.RankingErrorGroup), nil)
		return
	}
	var blocks []*statsBlock
	fallback := RenderGroupRankingLang(lang, group)
	if subject != nil {
		statsCtx, cancelStats := context.WithTimeout(ctx, 10*time.Second)
		stats, statsErr := h.rankingService.ReadMonthlyPlayerStats(statsCtx, chatID, subject.userID, group.System)
		cancelStats()
		if statsErr != nil {
			h.logger.WarnContext(ctx, "failed to read monthly stats", "chat_id", chatID, "user_id", subject.userID, "error", statsErr)
		} else {
			rank := 0
			for i, entry := range group.Entries {
				if entry.UserID == subject.userID {
					rank = i + 1
					break
				}
			}
			block := buildStatsBlock("stats", lang, subject,
				groupStatsSubtitle(lang, rank, groupTitle), stats, awaitAvatar(avatarCh))
			blocks = append(blocks, block)
			fallback += "\n\n" + block.text()
		}
	}
	richHTML := renderGroupRankingRich(lang, group)
	for _, b := range blocks {
		richHTML += b.html()
	}
	h.sendRankingRich(ctx, chatID, richHTML, fallback, blocks)
}

// RenderUserMonthlyRankings formats the user's monthly points per group for private chat.
func RenderUserMonthlyRankings(rankings ranking.UserMonthlyRankings) string {
	return RenderUserMonthlyRankingsLang(i18n.PT, rankings)
}

func RenderUserMonthlyRankingsLang(lang i18n.Lang, rankings ranking.UserMonthlyRankings) string {
	title := i18n.T(lang, i18n.RankingYourTitle)
	if month := localizedMonthName(lang, rankings.MonthName, rankings.MonthStart); month != "" {
		title += " · " + month
	}
	title += "\n\n"

	hasUpdated := rankings.Updated != nil && len(rankings.Updated.Entries) > 0
	hasLegacy := rankings.Legacy != nil && len(rankings.Legacy.Entries) > 0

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

// handlePrivateRanking sends the user's monthly rankings per system, each
// section with its statistics card folded below it (aggregated across the
// groups playing that system). One normal rich message, no draft.
func (h *CommandHandler) handlePrivateRanking(ctx context.Context, chatID int64, subject *rankingSubject, lang i18n.Lang) {
	avatarCh := h.fetchAvatarAsync(ctx, subject.userID)
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	rankings, err := h.rankingService.ListUserMonthlyRankings(readCtx, subject.userID)
	cancel()
	if err != nil {
		sendCtx, cancelSend := context.WithTimeout(ctx, 10*time.Second)
		defer cancelSend()
		h.logger.WarnContext(ctx, "failed to read private monthly ranking", "chat_id", chatID, "user_id", subject.userID, "error", err)
		h.reply(sendCtx, chatID, i18n.T(lang, i18n.RankingErrorPrivate), nil)
		return
	}
	avatar := awaitAvatar(avatarCh)
	blocks := map[groups.RankingSystem]*statsBlock{}
	var ordered []*statsBlock
	fallback := RenderUserMonthlyRankingsLang(lang, rankings)
	for _, sec := range []*ranking.UserMonthlyRankingSection{rankings.Updated, rankings.Legacy} {
		if sec == nil || len(sec.Entries) == 0 {
			continue
		}
		statsCtx, cancelStats := context.WithTimeout(ctx, 10*time.Second)
		stats, statsErr := h.rankingService.ReadMonthlyPlayerStats(statsCtx, 0, subject.userID, sec.System)
		cancelStats()
		if statsErr != nil {
			h.logger.WarnContext(ctx, "failed to read monthly stats", "user_id", subject.userID, "error", statsErr)
			continue
		}
		subtitle := i18n.T(lang, i18n.CardAllGroups)
		if month := localizedMonthName(lang, rankings.MonthName, rankings.MonthStart); month != "" {
			subtitle = month + " · " + subtitle
		}
		block := buildStatsBlock("stats"+strconv.Itoa(len(ordered)+1), lang, subject, subtitle, stats, avatar)
		blocks[sec.System] = block
		ordered = append(ordered, block)
		fallback += "\n\n" + block.text()
	}
	h.sendRankingRich(ctx, chatID, rankingRichBody(lang, rankings, blocks), fallback, ordered)
}

func (h *CommandHandler) gameMarkup(lang i18n.Lang, view game.PublicGameView) *telego.InlineKeyboardMarkup {
	return makeGameButtons(lang, view)
}
