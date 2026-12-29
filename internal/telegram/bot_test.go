package telegram

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/mymmrac/telego"
)

func TestBot_StartupChecks(t *testing.T) {
	svc, _ := game.NewService()

	// 1. Inline mode disabled check
	mockAPI := newMockBotAPI()
	mockAPI.MeUser.SupportsInlineQueries = false

	bot := newTestBot(mockAPI, svc, nil, nil, time.Minute, nil)
	err := bot.Run(context.Background())
	if !errors.Is(err, ErrInlineModeDisabled) {
		t.Fatalf("expected ErrInlineModeDisabled, got %v", err)
	}

	// Existing webhook is removed safely before polling.
	mockAPI2 := newMockBotAPI()
	mockAPI2.WebhookInfo.URL = "https://example.com/webhook"
	bot2 := newTestBot(mockAPI2, svc, nil, nil, time.Minute, nil)
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- bot2.Run(ctx2) }()
	waitForCondition(t, "existing webhook deletion", func() bool {
		mockAPI2.mu.Lock()
		defer mockAPI2.mu.Unlock()
		return len(mockAPI2.DeleteWebhookCalls) == 1
	})
	cancel2()
	if err := <-done2; err != nil {
		t.Fatalf("polling with existing webhook: %v", err)
	}
	if len(mockAPI2.DeleteWebhookCalls) != 1 || mockAPI2.DeleteWebhookCalls[0].DropPendingUpdates {
		t.Fatalf("expected DeleteWebhook(false), got %#v", mockAPI2.DeleteWebhookCalls)
	}
}

func TestBot_RegistersCommandsPerLanguage(t *testing.T) {
	svc, _ := game.NewService()
	api := newMockBotAPI()
	bot := newTestBot(api, svc, nil, nil, time.Minute, nil)
	if err := bot.registerCommands(t.Context()); err != nil {
		t.Fatal(err)
	}
	registrations := api.GetCommandRegistrations()
	// 3 scopes x 4 languages; English is the default list (no code).
	if len(registrations) != 12 {
		t.Fatalf("expected 12 registrations, got %d", len(registrations))
	}
	seen := map[string]bool{}
	for _, registration := range registrations {
		seen[registration.Scope.ScopeType()+"/"+registration.LanguageCode] = true
		for _, cmd := range registration.Commands {
			if cmd.Command == "language" {
				t.Fatal("registered a /language command; language is a button")
			}
			if cmd.Description == "" {
				t.Fatalf("empty description for /%s (%s)", cmd.Command, registration.LanguageCode)
			}
		}
	}
	for _, scope := range []string{telego.ScopeTypeDefault, telego.ScopeTypeAllPrivateChats, telego.ScopeTypeAllGroupChats} {
		for _, code := range []string{"", "pt", "es", "ru"} {
			if !seen[scope+"/"+code] {
				t.Errorf("missing registration %s language %q", scope, code)
			}
		}
	}
	if len(api.DeletedCommandLanguages) != 0 {
		t.Fatalf("language lists must be registered, not deleted: %v", api.DeletedCommandLanguages)
	}
}

func TestBot_RunAndShutdown(t *testing.T) {
	svc, _ := game.NewService()
	mockAPI := newMockBotAPI()

	bot := newTestBot(mockAPI, svc, nil, nil, time.Minute, nil)

	ctx, cancel := context.WithCancel(context.Background())

	runErrChan := make(chan error, 1)
	go func() {
		runErrChan <- bot.Run(ctx)
	}()

	// Wait for startup and commands registration
	waitForCondition(t, "command registrations", func() bool {
		return len(mockAPI.GetCommandRegistrations()) == 12
	})

	registrations := mockAPI.GetCommandRegistrations()
	if len(registrations) != 12 {
		t.Fatalf("expected default, private and group registrations in 4 languages, got %d", len(registrations))
	}
	wantByScope := map[string][]string{
		telego.ScopeTypeDefault:         groupCommandNames(),
		telego.ScopeTypeAllPrivateChats: {"start", "help", "ranking", "stats", "x1new", "x1history"},
		telego.ScopeTypeAllGroupChats:   groupCommandNames(),
	}

	// The global group list uses the Portuguese spelling; the per-chat override
	// is installed only when an administrator switches the group to English.
	cmds := mockAPI.GetRegisteredCommands()
	if len(cmds) != len(wantByScope[telego.ScopeTypeAllGroupChats]) {
		t.Errorf("expected %d registered commands, got %d", len(wantByScope[telego.ScopeTypeAllGroupChats]), len(cmds))
	}

	for _, registration := range registrations {
		scope := registration.Scope.ScopeType()
		want, ok := wantByScope[scope]
		if !ok {
			t.Fatalf("unexpected command scope %q", scope)
		}
		got := make([]string, len(registration.Commands))
		for i := range registration.Commands {
			got[i] = registration.Commands[i].Command
		}
		if !slices.Equal(got, want) {
			t.Fatalf("commands for %s = %v, want %v", scope, got, want)
		}
	}

	// Send an update through long polling
	mockAPI.UpdatesChan <- telego.Update{
		UpdateID: 1,
		Message: &telego.Message{
			Chat: telego.Chat{ID: -10055, Type: "supergroup", Title: "UNO Group"},
			From: &telego.User{LanguageCode: "pt-br", ID: 1, FirstName: "Alice"},
			Text: "/newgame@unokamikaze",
		},
	}

	waitForCondition(t, "/newgame reply", func() bool {
		return mockAPI.LastSentMessage() != ""
	})

	lastMsg := mockAPI.LastSentMessage()
	if lastMsg == "" {
		t.Errorf("expected bot to process /newgame update from channel")
	}

	// Cancel context to initiate graceful shutdown
	cancel()

	select {
	case err := <-runErrChan:
		if err != nil {
			t.Fatalf("unexpected error from Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("bot Run did not exit cleanly within timeout")
	}
}

func TestBot_ResetUsesRecoveryLaneAndAllowsNewGame(t *testing.T) {
	svc, _ := game.NewService()
	mockAPI := newMockBotAPI()
	bot := newTestBot(mockAPI, svc, NewTokenStore(100, 10, time.Now, nil), NewRenderer(NewUserCache(100)), time.Minute, nil)
	defer bot.dispatcher.Stop(2 * time.Second)
	chatID := game.ChatID(-3001)
	ownerID := int64(10)
	if _, err := svc.Create(t.Context(), game.Actor{PlayerID: 10, ChatID: chatID}, game.CreateRequest{ChatName: "Recovery"}); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	if !bot.dispatcher.EnqueueChat(chatID, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
	}) {
		t.Fatal("failed to enqueue blocker")
	}
	waitSignal(t, started)
	for i := 0; i < ChatQueueCapacity; i++ {
		if !bot.dispatcher.EnqueueChat(chatID, func(context.Context) {}) {
			t.Fatalf("normal queue saturated early at %d", i)
		}
	}
	reset := telego.Update{UpdateID: 900, Message: &telego.Message{
		Chat: telego.Chat{ID: int64(chatID), Type: "supergroup"},
		From: &telego.User{LanguageCode: "pt-br", ID: ownerID}, Text: "/reset@unokamikaze",
	}}
	if !bot.submitUpdate(t.Context(), reset) {
		t.Fatal("reset was rejected while normal queue was saturated")
	}
	waitSignal(t, mockAPI.SentMessageSignal)
	if _, err := svc.FindChatGame(t.Context(), chatID); !errors.Is(err, game.ErrNoActiveGame) {
		t.Fatalf("reset did not remove game: %v", err)
	}
	mockAPI.mu.Lock()
	messagesAfterReset := len(mockAPI.SentMessages)
	mockAPI.mu.Unlock()
	if !bot.submitUpdate(t.Context(), reset) {
		t.Fatal("duplicate reset should be acknowledged by dedupe")
	}
	barrier := make(chan struct{})
	if !bot.dispatcher.EnqueueRecovery(chatID, func(context.Context) { close(barrier) }) {
		t.Fatal("could not enqueue recovery barrier")
	}
	waitSignal(t, barrier)
	mockAPI.mu.Lock()
	if len(mockAPI.SentMessages) != messagesAfterReset {
		mockAPI.mu.Unlock()
		t.Fatal("duplicate reset update was processed twice")
	}
	mockAPI.mu.Unlock()

	create := telego.Update{UpdateID: 901, Message: &telego.Message{
		Chat: telego.Chat{ID: int64(chatID), Type: "supergroup", Title: "Recovery"},
		From: &telego.User{LanguageCode: "pt-br", ID: ownerID}, Text: "/newgame@unokamikaze",
	}}
	if !bot.submitUpdate(t.Context(), create) {
		t.Fatal("new command was not admitted after reset")
	}
	waitSignal(t, mockAPI.SentMessageSignal)
	if _, err := svc.FindChatGame(t.Context(), chatID); err != nil {
		t.Fatalf("new game failed after reset: %v", err)
	}
}
