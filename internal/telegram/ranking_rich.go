package telegram

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

// Private ranking is streamed as a rich draft (title, then one section at a
// time) and persisted with a final sendRichMessage. The draft is cosmetic:
// any draft failure is logged and the final message still goes out, and if
// the rich final is refused the plain-text rendering is sent instead, so the
// user always gets their ranking.
const (
	rankingDraftInterval = 350 * time.Millisecond
	rankingRichSendLimit = 10 * time.Second
	// Rich messages have their own size budget; keep the table comfortably
	// below the plain-text limit and fold the tail into a "… e mais N" row.
	rankingRichLimit = 3500
)

// rankingDraftSeq seeds draft ids; the Bot API requires a non-zero id and
// animates changes that reuse the same id, so each /ranking gets a fresh one.
var rankingDraftSeq atomic.Int64

func init() { rankingDraftSeq.Store(time.Now().Unix()) }

// rankingDraftSleep is swapped in tests so the flow does not really wait.
var rankingDraftSleep = func(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func rankingRichTitle(lang i18n.Lang, rankings ranking.UserMonthlyRankings) string {
	var text strings.Builder
	fmt.Fprintf(&text, "<h2>%s</h2>", html.EscapeString(i18n.T(lang, i18n.RankingYourTitle)))
	if month := localizedMonthName(lang, rankings.MonthName, rankings.MonthStart); month != "" {
		fmt.Fprintf(&text, "<p>%s</p>", html.EscapeString(month))
	}
	return text.String()
}

func rankingRichSection(lang i18n.Lang, sec *ranking.UserMonthlyRankingSection, header string, budget int) string {
	var text strings.Builder
	fmt.Fprintf(&text, "<h3>%s</h3>", header)
	fmt.Fprintf(&text, `<table bordered striped><tr><th>%s</th><th>%s</th></tr>`,
		html.EscapeString(i18n.T(lang, i18n.RankingGroupCol)),
		html.EscapeString(i18n.T(lang, i18n.RankingPointsCol)))
	shown := 0
	for _, entry := range sec.Entries {
		row := fmt.Sprintf("<tr><td>%s</td><td align=\"right\">%s</td></tr>",
			rankingGroupNameLang(lang, entry.GroupName, entry.ChatID),
			formatScoreLang(lang, sec.System, entry.ScoreUnits))
		if shown > 0 && text.Len()+len(row) > budget {
			break
		}
		text.WriteString(row)
		shown++
	}
	if omitted := len(sec.Entries) - shown; omitted > 0 {
		label := i18n.T(lang, i18n.RankingMoreGroups, strconv.Itoa(omitted))
		if omitted == 1 {
			label = i18n.T(lang, i18n.RankingMoreGroup)
		}
		fmt.Fprintf(&text, "<tr><td>%s</td><td></td></tr>", label)
	}
	fmt.Fprintf(&text, "<tr><td><b>%s</b></td><td align=\"right\"><b>%s</b></td></tr></table>",
		html.EscapeString(i18n.T(lang, i18n.RankingTotal)),
		formatScoreLang(lang, sec.System, sec.TotalScore))
	return text.String()
}

// rankingRichStages returns the progressive draft bodies and the final body:
// title alone, title plus the first section, then everything.
func rankingRichStages(lang i18n.Lang, rankings ranking.UserMonthlyRankings) []string {
	title := rankingRichTitle(lang, rankings)
	hasUpdated := rankings.Updated != nil && len(rankings.Updated.Entries) > 0
	hasLegacy := rankings.Legacy != nil && len(rankings.Legacy.Entries) > 0
	if !hasUpdated && !hasLegacy {
		return []string{
			title,
			title + "<hr/><p>" + html.EscapeString(i18n.T(lang, i18n.RankingEmptyPrivate)) + "</p>",
		}
	}
	stages := []string{title}
	current := title + "<hr/>"
	if hasUpdated {
		current += rankingRichSection(lang, rankings.Updated, i18n.T(lang, i18n.RankingPlacement), rankingRichLimit)
		stages = append(stages, current)
	}
	if hasLegacy {
		current += rankingRichSection(lang, rankings.Legacy, i18n.T(lang, i18n.RankingVictory), rankingRichLimit)
		stages = append(stages, current)
	}
	return stages
}

// sendPrivateRankingRich streams the draft stages and sends the final rich
// message, falling back to the plain-text rendering when the final is refused.
func (h *CommandHandler) sendPrivateRankingRich(ctx context.Context, chatID int64, lang i18n.Lang, rankings ranking.UserMonthlyRankings) {
	stages := rankingRichStages(lang, rankings)
	final := stages[len(stages)-1]
	drafts := stages[:len(stages)-1]
	draftID := int(rankingDraftSeq.Add(1))

	for _, stage := range drafts {
		draftCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
		err := h.bot.SendRichMessageDraft(draftCtx, &telego.SendRichMessageDraftParams{
			ChatID:      chatID,
			DraftID:     draftID,
			RichMessage: telego.InputRichMessage{HTML: stage},
		})
		cancel()
		if err != nil {
			h.logger.DebugContext(ctx, "ranking rich draft failed, sending final directly",
				"chat_id", chatID, "error", err.Error())
			break
		}
		rankingDraftSleep(ctx, rankingDraftInterval)
	}

	sendCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
	_, err := h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		RichMessage:     telego.InputRichMessage{HTML: final},
		ReplyParameters: replyParameters(ctx),
	})
	cancel()
	if err == nil {
		return
	}
	h.logger.WarnContext(ctx, "ranking rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, rankingRichSendLimit)
	defer cancelFallback()
	h.reply(fallbackCtx, chatID, RenderUserMonthlyRankingsLang(lang, rankings), nil)
}

// Group ranking (Opção 1, approved 2026-12-29): title plus a three-column
// table (# | Jogador | Pts) that fits the message width without sideways
// scrolling. Names are truncated with an ellipsis; points never are. The
// same table serves /ranking in the group and the ranking shown when a
// match ends (notifyPoints already routes both through handleRanking).

// rankingNameLimit caps the player name in runes (ellipsis included) so
// the # and Pts columns always fit on a phone-width message.
const rankingNameLimit = 18

func groupRankingTitle(lang i18n.Lang, group ranking.GroupRanking) string {
	if month := localizedMonthName(lang, group.MonthName, group.MonthStart); month != "" {
		if lang == i18n.PT || lang == i18n.ES {
			month = strings.ToLower(month[:1]) + month[1:]
		}
		return i18n.T(lang, i18n.RankingMonthTitle, month)
	}
	return i18n.T(lang, i18n.RankingGroupTitle)
}

// rankingPositionLabel is the # column: medals for the podium, plain
// numbers from 4th place on.
func rankingPositionLabel(position int) string {
	switch position {
	case 1:
		return "🥇"
	case 2:
		return "🥈"
	case 3:
		return "🥉"
	default:
		return strconv.Itoa(position)
	}
}

// rankingDisplayName truncates long names with an ellipsis so the table
// fits without lateral scrolling, then escapes for HTML.
func rankingDisplayName(name string, id int64) string {
	if name == "" {
		name = strconv.FormatInt(id, 10)
	}
	if utf8.RuneCountInString(name) > rankingNameLimit {
		runes := []rune(name)
		name = string(runes[:rankingNameLimit-1]) + "…"
	}
	return html.EscapeString(name)
}

// rankingPoints formats the Pts column: one decimal place for Colocação
// (rounded from the stored hundredths), plain integers for Vitória.
func rankingPoints(lang i18n.Lang, system groups.RankingSystem, score ranking.Units) string {
	if system == groups.Legacy {
		return strconv.FormatInt(int64(score)/100, 10)
	}
	tenths := (int64(score) + 5) / 10
	sep := ","
	if lang == i18n.EN {
		sep = "."
	}
	return fmt.Sprintf("%d%s%d", tenths/10, sep, tenths%10)
}

// renderGroupRankingRich renders the approved table with every ranked
// player that fits the rich size budget; the tail folds into a
// "… e mais N jogadores" row, mirroring the plain-text rendering.
func renderGroupRankingRich(lang i18n.Lang, group ranking.GroupRanking) string {
	var text strings.Builder
	fmt.Fprintf(&text, "<h2>%s</h2>", html.EscapeString(groupRankingTitle(lang, group)))
	if group.Total == 0 {
		fmt.Fprintf(&text, "<p>%s</p>", html.EscapeString(i18n.T(lang, i18n.RankingEmptyMonth)))
		return text.String()
	}
	fmt.Fprintf(&text, `<table bordered striped><tr><th align="center">#</th><th>%s</th><th align="right">%s</th></tr>`,
		html.EscapeString(i18n.T(lang, i18n.RankingPlayerCol)),
		html.EscapeString(i18n.T(lang, i18n.RankingPtsCol)))
	shown := 0
	for i, entry := range group.Entries {
		row := fmt.Sprintf("<tr><td align=\"center\">%s</td><td>%s</td><td align=\"right\"><b>%s</b></td></tr>",
			rankingPositionLabel(i+1),
			rankingDisplayName(entry.DisplayName, entry.UserID),
			rankingPoints(lang, group.System, entry.Score))
		if shown > 0 && text.Len()+len(row) > rankingRichLimit {
			break
		}
		text.WriteString(row)
		shown++
	}
	if remaining := group.Total - int64(shown); remaining > 0 {
		label := i18n.T(lang, i18n.RankingMorePlayers, strconv.FormatInt(remaining, 10))
		if remaining == 1 {
			label = i18n.T(lang, i18n.RankingMorePlayer)
		}
		fmt.Fprintf(&text, "<tr><td></td><td>%s</td><td></td></tr>", label)
	}
	text.WriteString("</table>")
	return text.String()
}

// sendGroupRankingRich sends the rich group table and falls back to the
// plain-text rendering when the rich format is refused.
func (h *CommandHandler) sendGroupRankingRich(ctx context.Context, chatID int64, lang i18n.Lang, group ranking.GroupRanking) {
	sendCtx, cancel := context.WithTimeout(ctx, rankingRichSendLimit)
	_, err := h.bot.SendRichMessage(sendCtx, &telego.SendRichMessageParams{
		ChatID:          telego.ChatID{ID: chatID},
		RichMessage:     telego.InputRichMessage{HTML: renderGroupRankingRich(lang, group)},
		ReplyParameters: replyParameters(ctx),
	})
	cancel()
	if err == nil {
		return
	}
	h.logger.WarnContext(ctx, "group ranking rich message failed, falling back to text",
		"chat_id", chatID, "error", err.Error())
	fallbackCtx, cancelFallback := context.WithTimeout(ctx, rankingRichSendLimit)
	defer cancelFallback()
	h.reply(fallbackCtx, chatID, RenderGroupRankingLang(lang, group), nil)
}
