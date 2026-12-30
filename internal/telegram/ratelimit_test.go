package telegram

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mymmrac/telego/telegoapi"
)

func TestSendRateLimiterBurstThenSpacing(t *testing.T) {
	limiter := newSendRateLimiter(100, 5) // 100/s, burst 5
	start := time.Now()
	for i := 0; i < 15; i++ {
		if err := limiter.Wait(context.Background()); err != nil {
			t.Fatalf("wait %d: %v", i, err)
		}
	}
	// 5 burst tokens are free; the other 10 arrive one every 10ms.
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Fatalf("15 sends at 100/s with burst 5 finished too fast: %v", elapsed)
	} else if elapsed > 2*time.Second {
		t.Fatalf("15 sends at 100/s took too long: %v", elapsed)
	}
}

func TestSendRateLimiterFIFOOrder(t *testing.T) {
	limiter := newSendRateLimiter(50, 1) // one token every 20ms
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	const waiters = 6
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for i := 0; i < waiters; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if err := limiter.Wait(context.Background()); err != nil {
				t.Errorf("waiter %d: %v", id, err)
				return
			}
			mu.Lock()
			order = append(order, id)
			mu.Unlock()
		}(i)
		// Stagger arrivals so the queue order is the launch order: only
		// launch the next waiter once this one is queued (or already
		// completed, if a token landed first).
		waitForCondition(t, "waiter enqueued", func() bool {
			mu.Lock()
			completed := len(order)
			mu.Unlock()
			limiter.mu.Lock()
			queued := len(limiter.queue)
			limiter.mu.Unlock()
			return completed+queued >= i+1
		})
	}
	wg.Wait()
	if len(order) != waiters {
		t.Fatalf("completed %d waiters, want %d", len(order), waiters)
	}
	for i, id := range order {
		if id != i {
			t.Fatalf("FIFO violated: completion order %v", order)
		}
	}
}

func TestSendRateLimiterCancelWhileWaiting(t *testing.T) {
	limiter := newSendRateLimiter(20, 1) // one token every 50ms
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancelled := make(chan error, 1)
	go func() { cancelled <- limiter.Wait(ctx) }()
	waitForCondition(t, "waiter enqueued", func() bool {
		limiter.mu.Lock()
		defer limiter.mu.Unlock()
		return len(limiter.queue) == 1
	})
	cancel()
	select {
	case err := <-cancelled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled wait err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled wait did not return")
	}
	// The cancelled waiter must not consume the next token: a fresh wait
	// still completes on the original schedule.
	start := time.Now()
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("wait after cancellation took %v; token was consumed by the cancelled waiter", elapsed)
	}
}

func TestSendRateLimiterCancelledContextConsumesNothing(t *testing.T) {
	limiter := newSendRateLimiter(1, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := limiter.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	start := time.Now()
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("burst token was consumed by cancelled wait: %v", elapsed)
	}
}

func TestRateLimitedMethods(t *testing.T) {
	limited := []string{
		"sendMessage", "sendRichMessage", "sendRichMessageDraft", "sendPhoto", "sendSticker",
		"editMessageText", "editMessageReplyMarkup", "editMessageCaption",
		"deleteMessage",
	}
	for _, method := range limited {
		if !isRateLimitedMethod(method) {
			t.Errorf("%s must pass through the send limiter", method)
		}
	}
	unlimited := []string{
		"answerInlineQuery", "answerCallbackQuery", "setMessageReaction",
		"getMe", "getChatMember", "getFile", "getUserProfilePhotos",
		"getUpdates", "getWebhookInfo", "getMyCommands",
		"setMyCommands", "deleteMyCommands", "setWebhook", "deleteWebhook",
	}
	for _, method := range unlimited {
		if isRateLimitedMethod(method) {
			t.Errorf("%s must not queue at the send limiter", method)
		}
	}
}

func TestSafeAPICallerQueuesSendsButNotAnswers(t *testing.T) {
	caller := &mockCaller{
		fn: func(ctx context.Context, url string, data *telegoapi.RequestData) (*telegoapi.Response, error) {
			return &telegoapi.Response{Ok: true}, nil
		},
	}
	// 1 send/s with burst capped at 1: the first send drains the bucket.
	safe := NewSafeAPICallerWithSendRate(caller, nil, 1)
	base := "https://api.telegram.org/bot123/"
	if _, err := safe.Call(context.Background(), base+"sendMessage", &telegoapi.RequestData{}); err != nil {
		t.Fatal(err)
	}
	// Answers are latency-critical and skip the door even with it empty.
	start := time.Now()
	if _, err := safe.Call(context.Background(), base+"answerInlineQuery", &telegoapi.RequestData{}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("answerInlineQuery queued at the send limiter: %v", elapsed)
	}
	// A second send waits for a token; the caller's timeout bounds the wait
	// and the API is never called.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := safe.Call(ctx, base+"sendMessage", &telegoapi.RequestData{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued send err = %v, want context.DeadlineExceeded", err)
	}
	if len(caller.calls) != 2 {
		t.Fatalf("API called %d times, want 2 (queued send must not reach it)", len(caller.calls))
	}
}
