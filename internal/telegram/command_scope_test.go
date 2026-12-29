package telegram

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/mymmrac/telego"
)

// A per-chat command menu left by an older build shadows the global group list,
// hiding commands such as /x1new. The first update from a chat must clear it,
// and later updates from the same chat must not repeat the API call.
func TestBotClearsStalePerChatCommandMenuOnce(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	bot := newTestBot(api, svc, nil, nil, time.Minute, nil)
	defer bot.dispatcher.Stop(time.Second)

	update := telego.Update{UpdateID: 1, Message: &telego.Message{
		MessageID: 1,
		Chat:      telego.Chat{ID: -100, Type: "supergroup"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 42, FirstName: "Ana"},
		Text:      "hello",
	}}
	if !bot.processUpdate(t.Context(), update) {
		t.Fatal("message update was not accepted")
	}

	if len(api.DeletedCommandScopes) != 1 {
		t.Fatalf("expected one per-chat delete, got %+v", api.DeletedCommandScopes)
	}
	if got := api.DeletedCommandScopes[0].ScopeType(); got != telego.ScopeTypeChat {
		t.Fatalf("wrong scope: %s", got)
	}

	// A fresh update/message, not a mutation of the first one: processUpdate
	// enqueues message handling on the chat lane, so the first message may
	// still be read asynchronously while this test runs. Reusing and mutating
	// it here races the lane goroutine (caught by -race in CI).
	second := telego.Update{UpdateID: 2, Message: &telego.Message{
		MessageID: 2,
		Chat:      telego.Chat{ID: -100, Type: "supergroup"},
		From:      &telego.User{LanguageCode: "pt-br", ID: 42, FirstName: "Ana"},
		Text:      "hello again",
	}}
	if !bot.processUpdate(t.Context(), second) {
		t.Fatal("second message update was not accepted")
	}
	if len(api.DeletedCommandScopes) != 1 {
		t.Fatalf("per-chat delete was repeated: %+v", api.DeletedCommandScopes)
	}
}

func TestBotClearsPerChatMenuForCallbackAndMyChatMember(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	bot := newTestBot(api, svc, nil, nil, time.Minute, nil)
	defer bot.dispatcher.Stop(time.Second)

	bot.processUpdate(t.Context(), telego.Update{UpdateID: 1, CallbackQuery: &telego.CallbackQuery{
		ID: "cb", From: telego.User{LanguageCode: "pt-br", ID: 42},
		Message: &telego.Message{MessageID: 7, Chat: telego.Chat{ID: -200, Type: "supergroup"}},
		Data:    "x1enter_dummy",
	}})
	bot.processUpdate(t.Context(), telego.Update{UpdateID: 2, MyChatMember: &telego.ChatMemberUpdated{
		Chat: telego.Chat{ID: -300, Type: "supergroup"},
		From: telego.User{LanguageCode: "pt-br", ID: 42},
	}})

	if len(api.DeletedCommandScopes) != 2 {
		t.Fatalf("expected two per-chat deletes, got %+v", api.DeletedCommandScopes)
	}
	for _, scope := range api.DeletedCommandScopes {
		if scope.ScopeType() != telego.ScopeTypeChat {
			t.Fatalf("wrong scope: %s", scope.ScopeType())
		}
	}
}
