package telegram

import (
	"context"
	"sync"
	"time"
)

// Telegram caps bot sends at roughly 30 messages per second across all
// chats. The lane dispatcher lets many groups act in parallel, so without a
// limiter the sends leave in bursts and the excess comes back as HTTP 429.
// sendRateLimiter is the single door those sends queue at: a token bucket
// with a small burst and a strict FIFO queue, so no chat can jump ahead of
// sends that arrived earlier and a bursting chat cannot starve the others
// beyond its place in line.
//
// Per-chat limits (1 msg/s in one chat, 20 msg/min in one group) are
// deliberately not enforced here, matching the upstream mau_mau_bot: game
// flow edits the same message repeatedly, and a per-chat bucket would delay
// the match itself. The global cap plus the existing 429 retry_after
// handling in SafeAPICaller covers the observed flood risk.
const (
	defaultSendRatePerSecond = 30
	// A single game action often sends a handful of messages at once
	// (edit + send + sticker). A burst of 5 lets normal play through
	// untouched while keeping any 1s window far from the Telegram cap.
	defaultSendBurst = 5
)

// rateLimitedMethods are the Bot API methods that deliver or mutate a
// message and therefore count against the send cap. Everything else stays
// outside the door:
//   - answerInlineQuery / answerCallbackQuery are latency-critical answers,
//     not message delivery; queueing them would expire the inline query or
//     leave the button spinning. They keep the 429 retry_after handling.
//   - get* reads (getMe, getChatMember, getFile, getUpdates, ...) do not
//     deliver messages.
//   - setMyCommands/deleteMyCommands/setWebhook/deleteWebhook are rare
//     administrative calls, mostly at startup.
var rateLimitedMethods = map[string]bool{
	"sendMessage":            true,
	"sendRichMessage":        true,
	"sendRichMessageDraft":   true,
	"sendPhoto":              true,
	"sendSticker":            true,
	"editMessageText":        true,
	"editMessageReplyMarkup": true,
	"editMessageCaption":     true,
	"deleteMessage":          true,
}

func isRateLimitedMethod(method string) bool {
	return rateLimitedMethods[method]
}

type rateWaiter struct {
	granted chan struct{}
	done    bool // granted (token already spent) or removed by cancellation
}

// sendRateLimiter is a FIFO token bucket. Wait blocks until a token is
// available or the context ends; the wait therefore counts against the
// caller's task timeout and cancellation (reset/shutdown) frees the place
// in line without consuming a token.
type sendRateLimiter struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64 // bucket capacity
	tokens float64
	last   time.Time
	queue  []*rateWaiter
	timer  *time.Timer
	now    func() time.Time
}

func newSendRateLimiter(perSecond, burst int) *sendRateLimiter {
	if perSecond <= 0 {
		perSecond = defaultSendRatePerSecond
	}
	if burst <= 0 {
		burst = defaultSendBurst
	}
	if burst > perSecond {
		burst = perSecond
	}
	return &sendRateLimiter{
		rate:   float64(perSecond),
		burst:  float64(burst),
		tokens: float64(burst),
		last:   time.Now(),
		now:    time.Now,
	}
}

// refillLocked adds tokens earned since the last refill. Caller holds mu.
func (l *sendRateLimiter) refillLocked() {
	now := l.now()
	if elapsed := now.Sub(l.last).Seconds(); elapsed > 0 {
		l.tokens += elapsed * l.rate
		if l.tokens > l.burst {
			l.tokens = l.burst
		}
		l.last = now
	}
}

// grantLocked releases queued waiters while tokens last and arms the timer
// for the next token when the queue is still non-empty. Caller holds mu.
func (l *sendRateLimiter) grantLocked() {
	l.refillLocked()
	for len(l.queue) > 0 && l.tokens >= 1 {
		l.tokens--
		waiter := l.queue[0]
		l.queue = l.queue[1:]
		waiter.done = true
		close(waiter.granted)
	}
	if len(l.queue) == 0 {
		if l.timer != nil {
			l.timer.Stop()
			l.timer = nil
		}
		return
	}
	if l.timer == nil {
		wait := time.Duration((1 - l.tokens) / l.rate * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		l.timer = time.AfterFunc(wait, func() {
			l.mu.Lock()
			l.timer = nil
			l.grantLocked()
			l.mu.Unlock()
		})
	}
}

func (l *sendRateLimiter) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	l.refillLocked()
	if len(l.queue) == 0 && l.tokens >= 1 {
		l.tokens--
		l.mu.Unlock()
		return nil
	}
	waiter := &rateWaiter{granted: make(chan struct{})}
	l.queue = append(l.queue, waiter)
	l.grantLocked()
	l.mu.Unlock()

	select {
	case <-waiter.granted:
		return nil
	case <-ctx.Done():
		l.mu.Lock()
		if waiter.done {
			// Granted at the same moment the context ended: the token
			// was spent but no send will happen, so give it back and
			// let the next in line use it.
			if l.tokens < l.burst {
				l.tokens++
			}
			l.grantLocked()
		} else {
			waiter.done = true
			for i, queued := range l.queue {
				if queued == waiter {
					l.queue = append(l.queue[:i], l.queue[i+1:]...)
					break
				}
			}
			l.grantLocked()
		}
		l.mu.Unlock()
		return ctx.Err()
	}
}
