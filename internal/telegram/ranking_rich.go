package telegram

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

// /ranking is one normal rich message (no draft since 2026-12-29): the
// month table first, the caller's statistics folded below it. If the rich
// send is refused the plain-text rendering goes instead, so the user
// always gets their ranking.
const (
	rankingRichSendLimit = 10 * time.Second
	// Rich messages have their own size budget; keep the table comfortably
	// below the plain-text limit and fold the tail into a "… e mais N" row.
	rankingRichLimit = 3500
)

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
	// The total is the caller's own line in the private table (every row
	// above it is one of their groups): mark it like the highlighted row
	// of the group ranking.
	fmt.Fprintf(&text, "<tr><td><b>%s</b></td><td align=\"right\"><b>%s</b></td></tr></table>",
		html.EscapeString(i18n.T(lang, i18n.RankingTotal)),
		formatScoreLang(lang, sec.System, sec.TotalScore))
	return text.String()
}

// rankingRichBody renders the private ranking for ONE system: title, that
// system's section and its folded statistics block. The other system is
// one button tap away, editing the same message.
func rankingRichBody(lang i18n.Lang, rankings ranking.UserMonthlyRankings, system groups.RankingSystem, blocks map[groups.RankingSystem]*statsBlock) string {
	title := rankingRichTitle(lang, rankings)
	sec, header := rankings.Updated, i18n.T(lang, i18n.RankingPlacement)
	if system == groups.Legacy {
		sec, header = rankings.Legacy, i18n.T(lang, i18n.RankingVictory)
	}
	if sec == nil || len(sec.Entries) == 0 {
		return title + "<hr/><p>" + html.EscapeString(i18n.T(lang, i18n.RankingEmptyPrivate)) + "</p>"
	}
	current := title + "<hr/>" + rankingRichSection(lang, sec, header, rankingRichLimit)
	if b := blocks[system]; b != nil {
		current += b.html()
	}
	return current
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
// "… e mais N jogadores" row, mirroring the plain-text rendering. The
// highlightUserID row (whoever asked with /ranking, or the winner after
// a match) stands out bold on all three cells, no marker
// (Gabriel, 2026-12-29).
func renderGroupRankingRich(lang i18n.Lang, group ranking.GroupRanking, highlightUserID int64) string {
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
		position := rankingPositionLabel(i + 1)
		name := rankingDisplayName(entry.DisplayName, entry.UserID)
		points := rankingPoints(lang, group.System, entry.Score)
		var row string
		if highlightUserID != 0 && entry.UserID == highlightUserID {
			row = fmt.Sprintf("<tr><td align=\"center\"><b>%s</b></td><td><b>%s</b></td><td align=\"right\"><b>%s</b></td></tr>",
				position, name, points)
		} else {
			row = fmt.Sprintf("<tr><td align=\"center\">%s</td><td>%s</td><td align=\"right\"><b>%s</b></td></tr>",
				position, name, points)
		}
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
