package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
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
	stages := rankingRichStages(samplePrivateRankings())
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
	final := rankingRichStages(rankings)[2]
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
		From: &telego.User{ID: 777, FirstName: "Freddy"},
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
