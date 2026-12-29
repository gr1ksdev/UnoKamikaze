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

func init() {
	// Draft pacing is cosmetic; tests must not really wait between stages.
	rankingDraftSleep = func(context.Context, time.Duration) {}
}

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

func TestRankingRichStages(t *testing.T) {
	stages := rankingRichStages(i18n.PT, samplePrivateRankings())
	if len(stages) != 3 {
		t.Fatalf("stages = %d, want 3: %q", len(stages), stages)
	}
	if !strings.Contains(stages[0], "<h2>🏆 Seus rankings</h2>") || !strings.Contains(stages[0], "Dezembro") {
		t.Fatalf("title stage: %s", stages[0])
	}
	if strings.Contains(stages[0], "Colocação") {
		t.Fatalf("title stage must not contain sections: %s", stages[0])
	}
	if !strings.Contains(stages[1], "⚡ Colocação") || !strings.Contains(stages[1], "᯽UNO᯽") ||
		!strings.Contains(stages[1], "10,00 pts") || strings.Contains(stages[1], "Vitória") {
		t.Fatalf("first section stage: %s", stages[1])
	}
	final := stages[2]
	for _, want := range []string{"🕹️ Vitória", "Uno teste", "34 pts", "<b>Total</b>", "<table"} {
		if !strings.Contains(final, want) {
			t.Fatalf("final missing %q: %s", want, final)
		}
	}
}

func TestRankingRichEscapesGroupName(t *testing.T) {
	rankings := samplePrivateRankings()
	rankings.Updated.Entries[0].GroupName = `<b>hack</b>|x
y`
	final := rankingRichStages(i18n.PT, rankings)[2]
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
		Chat: telego.Chat{ID: 777, Type: "private"},
		From: &telego.User{ID: 777, FirstName: "Freddy", LanguageCode: "pt-br"},
		Text: "/ranking@unokamikaze",
	})
}

func TestPrivateRankingDraftThenFinal(t *testing.T) {
	api := newMockBotAPI()
	sendPrivateRanking(privateRankingBot(api))

	if got := strings.Join(api.RichCallOrder, ","); got != "draft,draft,final" {
		t.Fatalf("call order = %s, want draft,draft,final", got)
	}
	if len(api.SentRichDrafts) != 2 || len(api.SentRichMessages) != 1 {
		t.Fatalf("drafts=%d finals=%d", len(api.SentRichDrafts), len(api.SentRichMessages))
	}
	draftID := api.SentRichDrafts[0].DraftID
	if draftID == 0 {
		t.Fatal("draft_id must be non-zero")
	}
	for _, d := range api.SentRichDrafts {
		if d.DraftID != draftID || d.ChatID != 777 {
			t.Fatalf("draft params: %+v", d)
		}
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("plain text must not be sent on rich success: %+v", api.SentMessages)
	}
}

func TestPrivateRankingDraftFailureStillSendsFinal(t *testing.T) {
	api := newMockBotAPI()
	api.SendRichDraftErr = errors.New("draft rejected")
	sendPrivateRanking(privateRankingBot(api))

	if len(api.SentRichMessages) != 1 {
		t.Fatalf("final rich must go out despite draft failure: %+v", api.SentRichMessages)
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("no text fallback expected: %+v", api.SentMessages)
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
		!strings.Contains(text, "• Uno teste · 34 pts") {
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
	html := renderGroupRankingRich(i18n.PT, sampleGroupRanking())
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

func TestGroupRankingRichLegacyIntegersAndEmpty(t *testing.T) {
	group := sampleGroupRanking()
	group.System = groups.Legacy
	group.Entries[0].Score = 3400
	html := renderGroupRankingRich(i18n.PT, group)
	if !strings.Contains(html, "<b>34</b>") || strings.Contains(html, "34,0") {
		t.Fatalf("legacy points must be integers: %s", html)
	}
	empty := renderGroupRankingRich(i18n.PT, ranking.GroupRanking{MonthName: "Dezembro"})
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
	html := renderGroupRankingRich(i18n.PT, group)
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
	b.cmdHandler.handleRanking(context.Background(), -100, i18n.PT)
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
	if html != renderGroupRankingRich(i18n.PT, sampleGroupRanking()) {
		t.Fatalf("post-game ranking differs from /ranking table: %s", html)
	}
}

// /ranking and /stats follow the user's language in all four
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
		{i18n.PT, "Ranking de dezembro", "Jogador", "Seus rankings", "Dezembro", "Suas estatísticas globais", "Partidas pontuadas: 3"},
		{i18n.EN, "December ranking", "Player", "Your rankings", "December", "Your global statistics", "Scored games: 3"},
		{i18n.ES, "Ranking de diciembre", "Jugador", "Tus rankings", "Diciembre", "Tus estadísticas globales", "Partidas puntuadas: 3"},
		{i18n.RU, "Рейтинг за декабрь", "Игрок", "Ваши рейтинги", "декабрь", "Ваша общая статистика", "Игр с очками: 3"},
	} {
		group := renderGroupRankingRich(tc.lang, sampleGroupRanking())
		if !strings.Contains(group, tc.groupTitle) || !strings.Contains(group, tc.playerCol) {
			t.Errorf("%s group ranking missing %q/%q: %s", tc.lang, tc.groupTitle, tc.playerCol, group)
		}
		private := rankingRichStages(tc.lang, samplePrivateRankings())
		final := private[len(private)-1]
		if !strings.Contains(final, tc.yourTitle) || !strings.Contains(final, tc.month) {
			t.Errorf("%s private ranking missing %q/%q: %s", tc.lang, tc.yourTitle, tc.month, final)
		}
		renderer := NewRenderer(NewUserCache(10))
		stats := renderer.RenderPlayerStats(tc.lang,
			ranking.PlayerStats{System: groups.Updated, Games: 3, Wins: 1, Score: 700}, "")
		if !strings.Contains(stats, tc.statsTitle) || !strings.Contains(stats, tc.statsGames) {
			t.Errorf("%s stats missing %q/%q: %s", tc.lang, tc.statsTitle, tc.statsGames, stats)
		}
		empty := renderGroupRankingRich(tc.lang, ranking.GroupRanking{MonthName: "Dezembro"})
		if strings.Contains(empty, "Ainda não há") && tc.lang != i18n.PT {
			t.Errorf("%s empty ranking still Portuguese: %s", tc.lang, empty)
		}
	}
	// English decimal separator in the Pts column.
	if got := renderGroupRankingRich(i18n.EN, sampleGroupRanking()); !strings.Contains(got, "<b>48.5</b>") {
		t.Errorf("english ranking must use dot decimals: %s", got)
	}
}
