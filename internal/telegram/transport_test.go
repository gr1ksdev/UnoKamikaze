package telegram

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/config"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/mymmrac/telego"
)

func TestWebhookHandlerSecurityAndDecode(t *testing.T) {
	svc, _ := game.NewService()
	b := New(newMockBotAPI(), svc, nil, nil, time.Minute, nil)
	h := b.webhookHandler("secret")
	for _, tc := range []struct {
		name, method, secret, body string
		want                       int
	}{
		{"method", "GET", "secret", "{}", http.StatusMethodNotAllowed},
		{"secret", "POST", "wrong", "{}", http.StatusForbidden},
		{"json", "POST", "secret", "nope", http.StatusBadRequest},
		{"valid", "POST", "secret", `{"update_id":42}`, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/", strings.NewReader(tc.body))
			req.Header.Set(telego.WebhookSecretTokenHeader, tc.secret)
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != tc.want {
				t.Fatalf("status=%d want %d", rr.Code, tc.want)
			}
		})
	}
	_ = json.Valid
}

func TestUpdateDeduper(t *testing.T) {
	now := time.Unix(100, 0)
	d := newUpdateDeduper(func() time.Time { return now })
	if !d.reserve(1) || d.reserve(1) {
		t.Fatal("duplicate should be rejected")
	}
	d.commit(1)
	if d.reserve(1) {
		t.Fatal("committed duplicate should be rejected")
	}
	if !d.reserve(2) {
		t.Fatal("new update rejected")
	}
	d.release(2)
	if !d.reserve(2) {
		t.Fatal("released update should be accepted")
	}
}

func TestWebhookStartupAlwaysSetsWebhook(t *testing.T) {
	api := newMockBotAPI()
	svc, _ := game.NewService()
	b := New(api, svc, nil, nil, time.Minute, nil)
	b.SetTransport(TransportConfig{Mode: TransportWebhook, WebhookURL: "https://example.com/telegram", WebhookSecret: "secret", ListenAddr: "127.0.0.1:0"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()
	deadline := time.After(2 * time.Second)
	for {
		api.mu.Lock()
		n := len(api.SetWebhookCalls)
		api.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("SetWebhook not called")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if api.SetWebhookCalls[0].SecretToken != "secret" || api.SetWebhookCalls[0].DropPendingUpdates {
		t.Fatalf("unexpected params: %#v", api.SetWebhookCalls[0])
	}
}

func TestSharedWebhookUsesDerivedSecret(t *testing.T) {
	for _, keyByte := range []byte{1, 2} {
		cfg := &config.Config{SecretKey: bytes.Repeat([]byte{keyByte}, 32)}
		secret := cfg.WebhookSecret()
		api := newMockBotAPI()
		svc, _ := game.NewService()
		b := New(api, svc, nil, nil, time.Minute, nil)
		b.SetTransport(TransportConfig{Mode: TransportWebhook, WebhookURL: "https://bot.example/telegram", WebhookSecret: secret, ListenAddr: "127.0.0.1:0"})
		ctx, cancel := context.WithCancel(t.Context())
		b.SetReadyCallback(cancel)
		if err := b.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if len(api.SetWebhookCalls) != 1 || api.SetWebhookCalls[0].SecretToken != secret || api.SetWebhookCalls[0].DropPendingUpdates {
			t.Fatal("registration lost secret or pending updates")
		}
		for _, token := range []string{secret, "", "wrong", base64.RawURLEncoding.EncodeToString(cfg.SecretKey)} {
			request := httptest.NewRequest("POST", "/telegram", strings.NewReader(`{"update_id":123}`))
			request.Header.Set(telego.WebhookSecretTokenHeader, token)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			b.webhookHandler(secret).ServeHTTP(recorder, request)
			want := http.StatusForbidden
			if token == secret {
				want = http.StatusOK
			}
			if recorder.Code != want {
				t.Fatalf("derived secret authentication status=%d want=%d", recorder.Code, want)
			}
		}
	}
}

func TestWebhookRegistrationRetriesTransientFailure(t *testing.T) {
	api := newMockBotAPI()
	api.SetWebhookErrs = []error{errors.New("temporary telegram failure")}
	svc, _ := game.NewService()
	b := New(api, svc, nil, nil, time.Minute, nil)
	defer b.dispatcher.Stop(time.Second)
	b.retrySleep = func(context.Context, time.Duration) error { return nil }

	if err := b.registerWebhook(context.Background(), TransportConfig{WebhookURL: "https://example.com/telegram", WebhookSecret: "secret"}); err != nil {
		t.Fatalf("register webhook: %v", err)
	}
	if len(api.SetWebhookCalls) != 2 {
		t.Fatalf("expected 2 setWebhook attempts, got %d", len(api.SetWebhookCalls))
	}
	if api.SetWebhookCalls[1].SecretToken != "secret" || api.SetWebhookCalls[1].DropPendingUpdates {
		t.Fatalf("unexpected webhook params: %#v", api.SetWebhookCalls[1])
	}
}

func TestWebhookHandlerReturns503WhenDispatcherStopped(t *testing.T) {
	svc, _ := game.NewService()
	b := New(newMockBotAPI(), svc, nil, nil, time.Minute, nil)
	b.dispatcher.Stop(time.Second)

	body := `{"update_id":77,"message":{"message_id":1,"chat":{"id":-1001,"type":"supergroup"},"from":{"id":1,"first_name":"Alice"},"text":"/newgame"}}`
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(telego.WebhookSecretTokenHeader, "secret")
	recorder := httptest.NewRecorder()
	b.webhookHandler("secret").ServeHTTP(recorder, req)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
