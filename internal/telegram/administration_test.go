package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/mymmrac/telego"
)

// administrationFixture prepares a running game with an owner, a stuck player
// and a second participant.
func administrationFixture(t *testing.T) (*CommandHandler, *game.Service, game.PublicGameView, *mockBotAPI) {
	return administrationFixtureWithPolicy(t, game.DefaultTurnPolicy)
}

func administrationFixtureWithPolicy(t *testing.T, policy game.TurnPolicy) (*CommandHandler, *game.Service, game.PublicGameView, *mockBotAPI) {
	t.Helper()
	api := newMockBotAPI()
	svc, _ := game.NewService(game.WithTurnPolicy(policy))
	h := NewCommandHandler(api, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)

	chat := telego.Chat{ID: -700, Type: "supergroup", Title: "Sala Admin"}
	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, Text: "/newgame@unokamikaze"})
	for _, id := range []int64{1, 2, 3} {
		h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: id, FirstName: "Jogador"}, Text: "/join@unokamikaze"})
	}
	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, Text: "/start@unokamikaze"})

	summary, err := svc.FindChatGame(t.Context(), -700)
	if err != nil {
		t.Fatal(err)
	}
	view, err := svc.PublicView(t.Context(), summary.GameID)
	if err != nil {
		t.Fatal(err)
	}
	return h, svc, view, api
}

func TestPularAdvancesTheTurnForTheCurrentPlayer(t *testing.T) {
	h, svc, view, api := administrationFixture(t)
	before := view.CurrentTurn
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: int64(before), FirstName: "Da vez"},
		Text: "/skip@unokamikaze",
	})
	after, err := svc.PublicView(t.Context(), view.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if after.CurrentTurn == before || after.Revision != view.Revision+1 {
		t.Fatalf("turn not advanced: %+v", after)
	}
	last := plainGameplay(api.LastSentMessage())
	if !strings.Contains(last, "foi pulado") || !strings.Contains(last, "Vez de:") {
		t.Fatalf("unexpected reply: %s", last)
	}
	if strings.Contains(last, "🃏 Topo:") || strings.Contains(last, "👥") {
		t.Fatalf("skip message leaked the detailed state: %s", last)
	}
}

func TestPularIsRefusedBeforeTheDeadline(t *testing.T) {
	h, svc, view, api := administrationFixture(t)
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Comum"},
		Text: "/skip@unokamikaze",
	})
	after, err := svc.PublicView(t.Context(), view.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != view.Revision {
		t.Fatal("early skip changed the game")
	}
	last := api.LastSentMessage()
	if !strings.Contains(last, "Aguarde") {
		t.Fatalf("unexpected reply: %s", last)
	}
}

func TestPularIsAllowedForAnyParticipantAfterTheDeadline(t *testing.T) {
	fast := game.TurnPolicy{Initial: time.Nanosecond, Min: time.Nanosecond, Penalty: time.Nanosecond}
	h, svc, view, api := administrationFixtureWithPolicy(t, fast)
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Comum"},
		Text: "/skip@unokamikaze",
	})
	after, err := svc.PublicView(t.Context(), view.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if after.CurrentTurn == view.CurrentTurn || after.Revision != view.Revision+1 {
		t.Fatalf("skip not applied: %+v", after)
	}
	last := plainGameplay(api.LastSentMessage())
	if !strings.Contains(last, "foi pulado") || !strings.Contains(last, "Vez de:") {
		t.Fatalf("unexpected reply: %s", last)
	}
}

func TestExpulsarRemovesTheRepliedPlayer(t *testing.T) {
	h, svc, view, api := administrationFixture(t)
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"},
		Text: "/kick@unokamikaze",
		ReplyToMessage: &telego.Message{
			MessageID: 7,
			From:      &telego.User{LanguageCode: "pt-br", ID: 3, FirstName: "Alvo"},
		},
	})
	after, err := svc.PublicView(t.Context(), view.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != view.Revision+1 {
		t.Fatalf("game not changed: %+v", after)
	}
	for _, p := range after.Players {
		if p.ID == 3 && p.Active {
			t.Fatal("expelled player still active")
		}
	}
	last := api.SentMessages[len(api.SentMessages)-1]
	if !strings.Contains(last.Text, "expulso") {
		t.Fatalf("unexpected reply: %s", last.Text)
	}
}

func TestExpulsarRequiresATarget(t *testing.T) {
	h, svc, view, api := administrationFixture(t)
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"},
		Text: "/kick@unokamikaze",
	})
	after, err := svc.PublicView(t.Context(), view.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != view.Revision {
		t.Fatal("game changed without a target")
	}
	last := api.SentMessages[len(api.SentMessages)-1]
	if !strings.Contains(last.Text, "Responda") {
		t.Fatalf("unexpected reply: %s", last.Text)
	}
}

func TestStatsAliasReportsRankingWithFoldedStats(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	h := NewCommandHandler(api, svc, NewRenderer(NewUserCache(100)), NewTokenStore(100, 10, time.Now, nil), "unokamikaze", nil)
	h.rankingService = &ranking.Service{Repository: &mockPrivateRankingRepo{
		onListGroup: func(_ context.Context, chatID int64, _ time.Time) (ranking.GroupRanking, error) {
			return ranking.GroupRanking{
				System: groups.Updated, MonthName: "Dezembro", Total: 1,
				Entries: []ranking.Entry{{UserID: 42, DisplayName: "Freddy", Score: 1200}},
			}, nil
		},
		onMonthlyStats: func(_ context.Context, chatID, userID int64, system groups.RankingSystem, _ time.Time) (ranking.MonthlyPlayerStats, error) {
			if chatID != -700 || userID != 42 {
				t.Fatalf("unexpected scope: %d %d", chatID, userID)
			}
			return ranking.MonthlyPlayerStats{
				System: system, Games: 7, Wins: 2, LastPlaces: 1,
				CurrentStreak: 3, BestStreak: 3, Score: 1200, PositionSum: 15,
			}, nil
		},
	}}
	h.HandleMessage(t.Context(), &telego.Message{
		Chat: telego.Chat{ID: -700, Type: "supergroup", Title: "Sala Stats"},
		From: &telego.User{ID: 42, FirstName: "Freddy", LanguageCode: "pt-br"},
		Text: "/stats@unokamikaze",
	})
	if len(api.SentRichMessages) != 1 || len(api.SentPhotos) != 0 {
		t.Fatalf("rich=%d photos=%d", len(api.SentRichMessages), len(api.SentPhotos))
	}
	html := api.SentRichMessages[0].RichMessage.HTML
	for _, want := range []string{"🏆 Ranking de dezembro", "<details>", "📊 Minhas estatísticas"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q in %s", want, html)
		}
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("no loading/fallback message expected: %+v", api.SentMessages)
	}
}

func TestLobbyButtonStartsTheGame(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	b := New(api, svc, nil, nil, time.Minute, nil)
	defer b.dispatcher.Stop(time.Second)
	b.cmdHandler.botUsername = "unokamikaze"
	h := b.cmdHandler
	chat := telego.Chat{ID: -77, Type: "supergroup", Title: "Lobby Button"}

	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, Text: "/newgame@unokamikaze"})
	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"}, Text: "/join@unokamikaze"})
	h.HandleMessage(t.Context(), &telego.Message{Chat: chat, From: &telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Other"}, Text: "/join@unokamikaze"})

	summary, err := svc.FindChatGame(t.Context(), -77)
	if err != nil {
		t.Fatal(err)
	}
	// The lobby message is the one from /newgame; /join only confirms entry.
	lobby := api.SentMessages[0]
	if strings.Contains(lobby.Text, "Regras:") {
		t.Fatalf("rules line still present in lobby: %s", lobby.Text)
	}
	markup, ok := lobby.ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if !ok || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 {
		t.Fatalf("missing lobby button: %+v", lobby.ReplyMarkup)
	}
	button := markup.InlineKeyboard[0][0]
	if button.Text != "▶️ Iniciar" || button.CallbackData != "start_"+string(summary.GameID) {
		t.Fatalf("wrong lobby button: %+v", button)
	}

	b.cbHandler.HandleCallback(t.Context(), &telego.CallbackQuery{
		ID:      "start",
		From:    telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Owner"},
		Message: &telego.Message{MessageID: 42, Chat: chat},
		Data:    button.CallbackData,
	})

	started, err := svc.PublicView(t.Context(), summary.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if started.Phase == uno.Lobby {
		t.Fatal("lobby button did not start the game")
	}
	if len(api.EditedMessages) != 1 {
		t.Fatalf("expected one edited lobby message: %+v", api.EditedMessages)
	}
	edit := api.EditedMessages[0]
	plainEdit := plainGameplay(edit.Text)
	if plainEdit != "🚀 Partida iniciada!" {
		t.Fatalf("lobby receipt must be only the announcement: %q", plainEdit)
	}
	if edit.ReplyMarkup == nil || len(edit.ReplyMarkup.InlineKeyboard) != 0 {
		t.Fatalf("lobby button was not removed: %+v", edit.ReplyMarkup)
	}

	// A new message carries the normal game flow, without the detailed state.
	if len(api.SentMessages) < 2 {
		t.Fatalf("expected a new start message: %+v", api.SentMessages)
	}
	flow := plainGameplay(api.LastSentMessage())
	if !strings.Contains(flow, "🚀 Partida iniciada!") || !strings.Contains(flow, "Vez de:") {
		t.Fatalf("start flow missing announcement or turn: %q", flow)
	}
	if strings.Contains(flow, "🃏 Topo:") || strings.Contains(flow, "👥") {
		t.Fatalf("start flow leaked the detailed state: %q", flow)
	}
	if len(api.AnsweredCallbacks) == 0 || !strings.Contains(api.AnsweredCallbacks[0].Text, "iniciada") {
		t.Fatalf("callback not answered: %+v", api.AnsweredCallbacks)
	}
}

func TestTextStartDoesNotRepeatTheDetailedState(t *testing.T) {
	_, _, _, api := administrationFixture(t)
	last := plainGameplay(api.LastSentMessage())
	if !strings.Contains(last, "🚀 Partida iniciada!") || !strings.Contains(last, "Vez de:") {
		t.Fatalf("start message missing announcement or turn: %q", last)
	}
	if strings.Contains(last, "🃏 Topo:") || strings.Contains(last, "👥") {
		t.Fatalf("start message leaked the detailed state: %q", last)
	}
}
