package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/mymmrac/telego"
)

func samplePrivateRankings() ranking.UserMonthlyRankings {
	return ranking.UserMonthlyRankings{
		UserID:    777,
		MonthName: "Dezembro",
		Updated: &ranking.UserMonthlyRankingSection{
			System:     groups.Updated,
			Entries:    []ranking.UserGroupRankingEntry{{ChatID: -1, GroupName: "᯽UNO᯽", ScoreUnits: 1000}},
			TotalScore: 1000,
		},
		Legacy: &ranking.UserMonthlyRankingSection{
			System:     groups.Legacy,
			Entries:    []ranking.UserGroupRankingEntry{{ChatID: -2, GroupName: "Uno teste", ScoreUnits: 3400}},
			TotalScore: 3400,
		},
	}
}

func TestRankingRichBody(t *testing.T) {
	body := rankingRichBody(i18n.PT, samplePrivateRankings(), groups.Updated, nil)
	for _, want := range []string{
		"<h2>🏆 Seus rankings</h2>", "Dezembro", "⚡ Colocação", "᯽UNO᯽",
		"10,00 pts", "<b>Total</b>", "<table",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, "<details>") {
		t.Fatalf("no stats block expected without blocks: %s", body)
	}
	// One mode at a time: the other system is behind the switch button.
	if strings.Contains(body, "Uno teste") || strings.Contains(body, "34 pts") {
		t.Fatalf("legacy section leaked into placement view: %s", body)
	}
	legacy := rankingRichBody(i18n.PT, samplePrivateRankings(), groups.Legacy, nil)
	if !strings.Contains(legacy, "🕹️ Vitória") || !strings.Contains(legacy, "34 pts") ||
		strings.Contains(legacy, "᯽UNO᯽") {
		t.Fatalf("legacy view wrong: %s", legacy)
	}
}

func TestRankingRichEscapesGroupName(t *testing.T) {
	rankings := samplePrivateRankings()
	rankings.Updated.Entries[0].GroupName = `<b>hack</b>|x
y`
	final := rankingRichBody(i18n.PT, rankings, groups.Updated, nil)
	if strings.Contains(final, "<b>hack</b>") {
		t.Fatalf("group name not escaped: %s", final)
	}
	if !strings.Contains(final, "&lt;b&gt;hack&lt;/b&gt;") {
		t.Fatalf("escaped name missing: %s", final)
	}
}

func privateRankingBot(api *mockBotAPI) *Bot {
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	b.SetRankingService(&ranking.Service{Repository: &mockPrivateRankingRepo{
		onListUser: func(_ context.Context, userID int64, _ time.Time) (ranking.UserMonthlyRankings, error) {
			return samplePrivateRankings(), nil
		},
	}})
	return b
}

func sendPrivateRanking(b *Bot) {
	b.cmdHandler.HandleMessage(context.Background(), &telego.Message{
		MessageID: 42,
		Chat:      telego.Chat{ID: 777, Type: "private"},
		From:      &telego.User{ID: 777, FirstName: "Freddy", LanguageCode: "pt-br"},
		Text:      "/ranking@unokamikaze",
	})
}

func TestPrivateRankingSendsOneRichMessageNoDraft(t *testing.T) {
	api := newMockBotAPI()
	sendPrivateRanking(privateRankingBot(api))

	if len(api.SentRichDrafts) != 0 {
		t.Fatalf("draft must be gone: %+v", api.SentRichDrafts)
	}
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("finals=%d, want 1", len(api.SentRichMessages))
	}
	html := api.SentRichMessages[0].RichMessage.HTML
	// One mode at a time, one statistics block, switch buttons below.
	if strings.Count(html, "<details>") != 1 || !strings.Contains(html, "📊 Minhas estatísticas") {
		t.Fatalf("stats block missing or duplicated: %s", html)
	}
	if len(api.SentRichMessages[0].RichMessage.Media) != 1 {
		t.Fatalf("card media = %d, want 1", len(api.SentRichMessages[0].RichMessage.Media))
	}
	markup, _ := api.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if markup == nil || len(markup.InlineKeyboard) != 2 || len(markup.InlineKeyboard[0]) != 2 ||
		markup.InlineKeyboard[0][0].CallbackData != "rank_updated_42" ||
		markup.InlineKeyboard[0][1].CallbackData != "rank_legacy_42" {
		t.Fatalf("mode switch buttons missing: %+v", markup)
	}
	trash := markup.InlineKeyboard[1]
	if len(trash) != 1 || trash[0].Text != "🗑️" || trash[0].CallbackData != "rankdel_777_42" {
		t.Fatalf("trash button missing: %+v", trash)
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("plain text must not be sent on rich success: %+v", api.SentMessages)
	}
}

func TestPrivateRankingRichFailureFallsBackToText(t *testing.T) {
	api := newMockBotAPI()
	api.SendRichMessageErr = errors.New("rich rejected")
	sendPrivateRanking(privateRankingBot(api))

	if len(api.SentMessages) != 1 {
		t.Fatalf("expected one text fallback: %+v", api.SentMessages)
	}
	text := api.SentMessages[0].Text
	if !strings.Contains(text, "🏆 Seus rankings · Dezembro") || !strings.Contains(text, "• ᯽UNO᯽ · 10,00 pts") ||
		strings.Contains(text, "• Uno teste · 34 pts") {
		t.Fatalf("fallback text: %s", text)
	}
}

func sampleGroupRanking() ranking.GroupRanking {
	return ranking.GroupRanking{
		System:    groups.Updated,
		MonthName: "Dezembro",
		Total:     5,
		Entries: []ranking.Entry{
			{UserID: 1, DisplayName: "Freddy", Score: 4850},
			{UserID: 2, DisplayName: "Senzu", Score: 4400},
			{UserID: 3, DisplayName: "NomeBemCompridoDemais", Score: 3957},
			{UserID: 4, DisplayName: "Ana Clara", Score: 3100},
			{UserID: 5, DisplayName: "João Pedro", Score: 2750},
		},
	}
}

func TestGroupRankingRichTable(t *testing.T) {
	html := renderGroupRankingRich(i18n.PT, sampleGroupRanking(), 0)
	for _, want := range []string{
		"<h2>🏆 Ranking de dezembro</h2>",
		`<th align="center">#</th><th>Jogador</th><th align="right">Pts</th>`,
		`<td align="center">🥇</td><td>Freddy</td><td align="right"><b>48,5</b></td>`,
		`<td align="center">🥈</td><td>Senzu</td><td align="right"><b>44,0</b></td>`,
		// Long name truncated to 18 runes with ellipsis; 39,57 rounds to 39,6.
		`<td align="center">🥉</td><td>NomeBemCompridoDe…</td><td align="right"><b>39,6</b></td>`,
		`<td align="center">4</td><td>Ana Clara</td><td align="right"><b>31,0</b></td>`,
		`<td align="center">5</td><td>João Pedro</td><td align="right"><b>27,5</b></td>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "NomeBemCompridoDemais") {
		t.Fatalf("long name not truncated: %s", html)
	}
}

// Whoever asked with /ranking finds their own row bold; the other rows
// keep the approved layout untouched, in rich and fallback alike.
func TestGroupRankingHighlightsCallerRow(t *testing.T) {
	html := renderGroupRankingRich(i18n.PT, sampleGroupRanking(), 2)
	want := `<tr><td align="center"><b>🥈</b></td><td><b>Senzu</b></td><td align="right"><b>44,0</b></td></tr>`
	if !strings.Contains(html, want) {
		t.Fatalf("caller row not highlighted: %s", html)
	}
	if strings.Count(html, "<b>") != 7 { // 3 caller cells + 4 other points cells
		t.Fatalf("only the caller row may be bold: %s", html)
	}
	if !strings.Contains(html, `<td>Freddy</td>`) {
		t.Fatalf("other rows changed: %s", html)
	}
	// No highlight requested, or caller outside the table: no highlight.
	if got := renderGroupRankingRich(i18n.PT, sampleGroupRanking(), 0); strings.Contains(got, "<b>🥈</b>") {
		t.Fatalf("unexpected highlight without caller: %s", got)
	}
	if got := renderGroupRankingRich(i18n.PT, sampleGroupRanking(), 999); strings.Contains(got, "<b>🥈</b>") {
		t.Fatalf("unexpected highlight for absent caller: %s", got)
	}
	fallback := renderGroupRankingLang(i18n.PT, sampleGroupRanking(), 2)
	if !strings.Contains(fallback, "<b>🥈 Senzu · 44,00 pts</b>") ||
		strings.Contains(fallback, "<b>🥇 Freddy") {
		t.Fatalf("fallback highlight wrong: %s", fallback)
	}
	// Private ranking: the Total line is the caller's own row.
	private := rankingRichBody(i18n.PT, samplePrivateRankings(), groups.Updated, nil)
	if !strings.Contains(private, "<b>Total</b>") {
		t.Fatalf("private total not highlighted: %s", private)
	}
}

func TestGroupRankingRichLegacyIntegersAndEmpty(t *testing.T) {
	group := sampleGroupRanking()
	group.System = groups.Legacy
	group.Entries[0].Score = 3400
	html := renderGroupRankingRich(i18n.PT, group, 0)
	if !strings.Contains(html, "<b>34</b>") || strings.Contains(html, "34,0") {
		t.Fatalf("legacy points must be integers: %s", html)
	}
	empty := renderGroupRankingRich(i18n.PT, ranking.GroupRanking{MonthName: "Dezembro"}, 0)
	if !strings.Contains(empty, "🏆 Ranking de dezembro") ||
		!strings.Contains(empty, "Ainda não há partidas pontuadas neste mês.") ||
		strings.Contains(empty, "<table") {
		t.Fatalf("empty ranking: %s", empty)
	}
}

func TestGroupRankingRichRemainingRow(t *testing.T) {
	group := sampleGroupRanking()
	group.Total = 10000
	for i := len(group.Entries); i < ranking.MaxRankingEntries; i++ {
		group.Entries = append(group.Entries, ranking.Entry{
			UserID: int64(i + 1), DisplayName: "JogadorComNomeLongo", Score: ranking.Units(2000 - i),
		})
	}
	html := renderGroupRankingRich(i18n.PT, group, 0)
	if len(html) > rankingRichLimit+200 {
		t.Fatalf("rich ranking over budget: %d bytes", len(html))
	}
	if !strings.Contains(html, "… e mais ") || !strings.Contains(html, "jogadores</td>") {
		t.Fatalf("remaining row missing: %s", html[len(html)-300:])
	}
}

func groupRankingBot(api *mockBotAPI) *Bot {
	svc, _ := game.NewService()
	b := newTestBot(api, svc, nil, nil, 0, nil)
	b.SetRankingService(&ranking.Service{Repository: &mockPrivateRankingRepo{
		onListGroup: func(_ context.Context, _ int64, _ time.Time) (ranking.GroupRanking, error) {
			return sampleGroupRanking(), nil
		},
	}})
	return b
}

func TestGroupRankingCommandSendsRichTable(t *testing.T) {
	api := newMockBotAPI()
	b := groupRankingBot(api)
	b.cmdHandler.HandleMessage(context.Background(), &telego.Message{
		Chat: telego.Chat{ID: -100, Type: "supergroup"},
		From: &telego.User{ID: 777, FirstName: "Freddy", LanguageCode: "pt-br"},
		Text: "/ranking@unokamikaze",
	})
	if len(api.SentRichMessages) != 1 || len(api.SentMessages) != 0 {
		t.Fatalf("rich=%d text=%d", len(api.SentRichMessages), len(api.SentMessages))
	}
	if !strings.Contains(api.SentRichMessages[0].RichMessage.HTML, "🏆 Ranking de dezembro") {
		t.Fatalf("unexpected rich content: %s", api.SentRichMessages[0].RichMessage.HTML)
	}
}

func TestGroupRankingRichFailureFallsBackToText(t *testing.T) {
	api := newMockBotAPI()
	api.SendRichMessageErr = errors.New("rich rejected")
	b := groupRankingBot(api)
	b.cmdHandler.handleRanking(context.Background(), -100, i18n.PT, &rankingSubject{userID: 2, name: "Senzu"}, "Amigos", true)
	if len(api.SentMessages) != 1 {
		t.Fatalf("expected one text fallback: %+v", api.SentMessages)
	}
	if !strings.Contains(api.SentMessages[0].Text, "🥇 Freddy · 48,50 pts") {
		t.Fatalf("fallback text: %s", api.SentMessages[0].Text)
	}
}

func TestPostGameRankingIsSameRichTable(t *testing.T) {
	api := newMockBotAPI()
	b := groupRankingBot(api)
	seedSeenLanguage(b, i18n.PT, 1, 2)
	result := ranking.Result{
		ChatID:        -100,
		RankingSystem: groups.Updated,
		Players: []ranking.Player{
			{UserID: 1, DisplayName: "Freddy", Position: 1, FinalStatus: "playing", Score: 1000},
			{UserID: 2, DisplayName: "Senzu", Position: 2, FinalStatus: "playing", Score: 0},
		},
	}
	b.notifyPoints(context.Background(), result)
	// Points message first, then the same full rich ranking as /ranking.
	if len(api.SentMessages) != 1 || !strings.Contains(api.SentMessages[0].Text, "🏁 Partida encerrada") {
		t.Fatalf("points message: %+v", api.SentMessages)
	}
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("expected rich ranking after match: %+v", api.SentRichMessages)
	}
	html := api.SentRichMessages[0].RichMessage.HTML
	// Same table as /ranking, with the winner's row highlighted.
	table := renderGroupRankingRich(i18n.PT, sampleGroupRanking(), 1)
	if html != table {
		t.Fatalf("post-game ranking differs from /ranking table: %s", html)
	}
	if !strings.Contains(html, `<td><b>Freddy</b></td>`) {
		t.Fatalf("winner row not highlighted: %s", html)
	}
	// No statistics card after a match: nobody requested one. The card
	// only comes with /ranking (Gabriel, 2026-12-29).
	if strings.Contains(html, "<details>") || strings.Contains(html, "📊 Minhas estatísticas") ||
		strings.Contains(html, "tg://photo") || len(api.SentRichMessages[0].RichMessage.Media) != 0 {
		t.Fatalf("post-game ranking carries a stats card: %s", html)
	}
	// The trash button stays, owned by the winner, in danger (red).
	markup, _ := api.SentRichMessages[0].ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("post-game ranking keyboard: %+v", markup)
	}
	btn := markup.InlineKeyboard[0][0]
	if btn.Text != "🗑️" || btn.CallbackData != "rankdel_1_0" || btn.Style != telego.ButtonStyleDanger {
		t.Fatalf("post-game trash button = %+v", btn)
	}
}

// /ranking (and its /stats alias) follow the user's language in all four
// languages, month name included (Gabriel's beta report, 2026-12-29).
func TestRankingAndStatsFollowUserLanguage(t *testing.T) {
	for _, tc := range []struct {
		lang       i18n.Lang
		groupTitle string
		playerCol  string
		yourTitle  string
		month      string
		statsTitle string
		statsGames string
	}{
		{i18n.PT, "Ranking de dezembro", "Jogador", "Seus rankings", "Dezembro", "Minhas estatísticas", "Partidas"},
		{i18n.EN, "December ranking", "Player", "Your rankings", "December", "My statistics", "Games"},
		{i18n.ES, "Ranking de diciembre", "Jugador", "Tus rankings", "Diciembre", "Mis estadísticas", "Partidas"},
		{i18n.RU, "Рейтинг за декабрь", "Игрок", "Ваши рейтинги", "декабрь", "Моя статистика", "Игры"},
	} {
		group := renderGroupRankingRich(tc.lang, sampleGroupRanking(), 0)
		if !strings.Contains(group, tc.groupTitle) || !strings.Contains(group, tc.playerCol) {
			t.Errorf("%s group ranking missing %q/%q: %s", tc.lang, tc.groupTitle, tc.playerCol, group)
		}
		final := rankingRichBody(tc.lang, samplePrivateRankings(), groups.Updated, nil)
		if !strings.Contains(final, tc.yourTitle) || !strings.Contains(final, tc.month) {
			t.Errorf("%s private ranking missing %q/%q: %s", tc.lang, tc.yourTitle, tc.month, final)
		}
		block := buildStatsBlock("stats", tc.lang, &rankingSubject{userID: 1, name: "Ana"}, "", 2,
			ranking.MonthlyPlayerStats{System: groups.Updated, Games: 3, Wins: 1, Score: 700, PositionSum: 6}, 700, nil)
		if !strings.Contains(block.html(), tc.statsTitle) {
			t.Errorf("%s stats block missing %q: %s", tc.lang, tc.statsTitle, block.html())
		}
		if block.data.Stats[1].Label != tc.statsGames || block.data.Stats[1].Value != "3" {
			t.Errorf("%s card games box = %+v, want label %q value 3", tc.lang, block.data.Stats[1], tc.statsGames)
		}
		empty := renderGroupRankingRich(tc.lang, ranking.GroupRanking{MonthName: "Dezembro"}, 0)
		if strings.Contains(empty, "Ainda não há") && tc.lang != i18n.PT {
			t.Errorf("%s empty ranking still Portuguese: %s", tc.lang, empty)
		}
	}
	// English decimal separator in the Pts column.
	if got := renderGroupRankingRich(i18n.EN, sampleGroupRanking(), 0); !strings.Contains(got, "<b>48.5</b>") {
		t.Errorf("english ranking must use dot decimals: %s", got)
	}
}
