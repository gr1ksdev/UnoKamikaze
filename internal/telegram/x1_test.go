package telegram

import (
	"context"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
	"github.com/gr1ksdev/UnoKamikaze/internal/x1"
	"github.com/mymmrac/telego"
)

type mockX1Repository struct {
	opponents []x1.Opponent
	pair      x1.Pair
}

func (m *mockX1Repository) ListOpponents(context.Context, int64) ([]x1.Opponent, error) {
	return m.opponents, nil
}

func (m *mockX1Repository) GetPair(context.Context, int64, int64) (x1.Pair, error) {
	return m.pair, nil
}

func x1Fixture(t *testing.T) (*Bot, *mockBotAPI) {
	t.Helper()
	api := newMockBotAPI()
	svc, err := game.NewService()
	if err != nil {
		t.Fatal(err)
	}
	return newTestBot(api, svc, nil, nil, time.Minute, nil), api
}

func x1DuelID(t *testing.T, b *Bot, chatID game.ChatID) uno.GameID {
	t.Helper()
	summary, err := b.service.FindChatGame(t.Context(), chatID)
	if err != nil {
		t.Fatal(err)
	}
	return summary.GameID
}

func x1Keyboard(t *testing.T, markup telego.ReplyMarkup) []telego.InlineKeyboardButton {
	t.Helper()
	keyboard, ok := markup.(*telego.InlineKeyboardMarkup)
	if !ok || len(keyboard.InlineKeyboard) == 0 {
		t.Fatalf("missing inline keyboard: %+v", markup)
	}
	return keyboard.InlineKeyboard[0]
}

func TestX1NewSendsNormalMessageWithPrimaryButton(t *testing.T) {
	b, api := x1Fixture(t)
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
		MessageID: 10,
		Chat:      telego.Chat{ID: -100, Type: "group", Title: "Grupo"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Ana"},
		Text:      "/x1new@unokamikaze",
	})
	if len(api.SentMessages) != 1 {
		t.Fatalf("messages = %d, want 1", len(api.SentMessages))
	}
	msg := api.SentMessages[0]
	if msg.ParseMode != telego.ModeHTML {
		t.Fatalf("parse mode = %q, want HTML", msg.ParseMode)
	}
	for _, want := range []string{"Duelo 1x1", "Aguardando jogadores"} {
		if !strings.Contains(msg.Text, want) {
			t.Fatalf("challenge missing %q: %s", want, msg.Text)
		}
	}
	buttons := x1Keyboard(t, msg.ReplyMarkup)
	if len(buttons) != 1 || buttons[0].Text != "Entrar" || buttons[0].Style != telego.ButtonStylePrimary {
		t.Fatalf("wrong Entrar button: %+v", buttons)
	}
	if !strings.HasPrefix(buttons[0].CallbackData, "x1enter_") {
		t.Fatalf("wrong callback data: %q", buttons[0].CallbackData)
	}
	view, err := b.service.PublicView(t.Context(), x1DuelID(t, b, -100))
	if err != nil || view.Kind != game.KindX1 || view.Phase != uno.Lobby || len(view.Players) != 0 {
		t.Fatalf("lobby must start empty: %+v, %v", view, err)
	}
}

func TestX1EnterAndPlayStartTheDuel(t *testing.T) {
	b, api := x1Fixture(t)
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
		MessageID: 10,
		Chat:      telego.Chat{ID: -100, Type: "group", Title: "Grupo"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Ana"},
		Text:      "/x1new@unokamikaze",
	})
	id := x1DuelID(t, b, -100)

	b.cbHandler.HandleCallback(t.Context(), &telego.CallbackQuery{
		ID:   "cb1",
		Data: "x1enter_" + string(id),
		From: telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Ana"},
		Message: &telego.Message{
			MessageID: 11,
			Chat:      telego.Chat{ID: -100, Type: "group"},
		},
	})
	view, err := b.service.PublicView(t.Context(), id)
	if err != nil || len(view.Players) != 1 {
		t.Fatalf("players after first join = %d, err = %v", len(view.Players), err)
	}
	b.cbHandler.HandleCallback(t.Context(), &telego.CallbackQuery{
		ID:   "cb2",
		Data: "x1enter_" + string(id),
		From: telego.User{LanguageCode: "pt-br", ID: 2, FirstName: "Bia"},
		Message: &telego.Message{
			MessageID: 11,
			Chat:      telego.Chat{ID: -100, Type: "group"},
		},
	})
	view, err = b.service.PublicView(t.Context(), id)
	if err != nil || len(view.Players) != 2 {
		t.Fatalf("players = %d, err = %v", len(view.Players), err)
	}
	if len(api.EditedMessages) == 0 {
		t.Fatal("challenge was not edited")
	}
	edited := api.EditedMessages[len(api.EditedMessages)-1]
	if !strings.Contains(edited.Text, "Bia") {
		t.Fatalf("second player missing: %s", edited.Text)
	}
	buttons := x1Keyboard(t, edited.ReplyMarkup)
	if len(buttons) != 1 || buttons[0].Text != "Jogar" || buttons[0].Style != telego.ButtonStyleSuccess {
		t.Fatalf("wrong Jogar button: %+v", buttons)
	}
	if !strings.HasPrefix(buttons[0].CallbackData, "x1play_") {
		t.Fatalf("wrong callback data: %q", buttons[0].CallbackData)
	}

	// Any group member may press Jogar, not just the two players.
	b.cbHandler.HandleCallback(t.Context(), &telego.CallbackQuery{
		ID:   "cb3",
		Data: "x1play_" + string(id),
		From: telego.User{LanguageCode: "pt-br", ID: 999, FirstName: "Terceiro"},
		Message: &telego.Message{
			MessageID: 11,
			Chat:      telego.Chat{ID: -100, Type: "group"},
		},
	})
	view, err = b.service.PublicView(t.Context(), id)
	if err != nil || view.Phase != uno.TakingTurn {
		t.Fatalf("duel did not start: phase=%v err=%v", view.Phase, err)
	}
	edited = api.EditedMessages[len(api.EditedMessages)-1]
	if !strings.Contains(edited.Text, "Duelo iniciado") {
		t.Fatalf("started receipt missing: %s", edited.Text)
	}
	startText := api.SentMessages[len(api.SentMessages)-1].Text
	if !strings.Contains(startText, "Vez de:") || strings.Contains(startText, "Jogador ") {
		t.Fatalf("start announcement lost player names: %s", startText)
	}
}

func TestX1HistorySendsRichBlocks(t *testing.T) {
	b, api := x1Fixture(t)
	b.cmdHandler.x1Repo = &mockX1Repository{opponents: []x1.Opponent{{UserID: 2, Name: "Bia", Wins: 3, Losses: 1}}}
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
		MessageID: 20,
		Chat:      telego.Chat{ID: 555, Type: "private"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Ana"},
		Text:      "/x1history",
	})
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("rich messages = %d, want 1", len(api.SentRichMessages))
	}
	text := api.SentRichMessages[0].RichMessage.HTML
	for _, want := range []string{"Histórico de Duelos", "<blockquote>", "Ana x Bia", "<mark><b>3</b></mark>", "Seu Histórico de X1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("history missing %q: %s", want, text)
		}
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("plain fallback used while rich succeeded: %+v", api.SentMessages)
	}
}

func TestX1HistoryFallsBackToPlainMessage(t *testing.T) {
	b, api := x1Fixture(t)
	seedSeenLanguage(b, i18n.PT, 1, 2)
	api.SendRichMessageErr = errors.New("rich rejected")
	b.cmdHandler.x1Repo = &mockX1Repository{opponents: []x1.Opponent{{UserID: 2, Name: "Bia", Wins: 3, Losses: 1}}}
	b.cmdHandler.HandleMessage(t.Context(), &telego.Message{
		MessageID: 20,
		Chat:      telego.Chat{ID: 555, Type: "private"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Ana"},
		Text:      "/x1history",
	})
	if len(api.SentMessages) != 1 || !strings.Contains(api.SentMessages[0].Text, "Histórico de Duelos") {
		t.Fatalf("plain fallback missing: %+v", api.SentMessages)
	}
}

func TestX1DuelNotificationUsesFimDeDueloMessage(t *testing.T) {
	b, api := x1Fixture(t)
	seedSeenLanguage(b, i18n.PT, 1, 2)
	b.x1Repo = &mockX1Repository{pair: x1.Pair{NameA: "Ana", NameB: "Bia", WinsA: 3, WinsB: 2}}
	b.NotifyCommitted(t.Context(), ranking.Result{
		RoomType: ranking.RoomDuel,
		Origin:   "x1",
		GameID:   "duel-1",
		ChatID:   -100,
		Players: []ranking.Player{
			{UserID: 1, DisplayName: "Ana", Position: 1},
			{UserID: 2, DisplayName: "Bia", Position: 2},
		},
	})
	if len(api.SentRichMessages) != 1 {
		t.Fatalf("rich messages = %d, want 1", len(api.SentRichMessages))
	}
	text := api.SentRichMessages[0].RichMessage.HTML
	for _, want := range []string{"Fim de Duelo", "Confronto", "Placar", "Ana", "Bia", "<mark><b>3</b></mark>", "<b>2</b>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("duel result missing %q: %s", want, text)
		}
	}
	if len(api.SentMessages) != 0 {
		t.Fatalf("plain fallback used while rich succeeded: %+v", api.SentMessages)
	}
}

func TestX1DuelNotificationFallsBackToPlainMessage(t *testing.T) {
	b, api := x1Fixture(t)
	seedSeenLanguage(b, i18n.PT, 1, 2)
	api.SendRichMessageErr = errors.New("rich rejected")
	b.x1Repo = &mockX1Repository{pair: x1.Pair{NameA: "Ana", NameB: "Bia", WinsA: 3, WinsB: 2}}
	b.NotifyCommitted(t.Context(), ranking.Result{
		RoomType: ranking.RoomDuel,
		Origin:   "x1",
		GameID:   "duel-1",
		ChatID:   -100,
		Players: []ranking.Player{
			{UserID: 1, DisplayName: "Ana", Position: 1},
			{UserID: 2, DisplayName: "Bia", Position: 2},
		},
	})
	if len(api.SentMessages) != 1 || !strings.Contains(api.SentMessages[0].Text, "Fim de Duelo") {
		t.Fatalf("plain fallback missing: %+v", api.SentMessages)
	}
}
