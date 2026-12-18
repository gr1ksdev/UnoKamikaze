package telegram

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/mymmrac/telego"
)

func TestDispatcher_ChatOrder(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	chatID := game.ChatID(-100123)
	const count = 20

	var executed []int
	var mu sync.Mutex
	done := make(chan struct{})

	for i := 0; i < count; i++ {
		seq := i
		ok := d.EnqueueChat(chatID, func(ctx context.Context) {
			mu.Lock()
			executed = append(executed, seq)
			if len(executed) == count {
				close(done)
			}
			mu.Unlock()
		})
		if !ok {
			t.Fatalf("failed to enqueue task %d", seq)
		}
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for tasks")
	}

	mu.Lock()
	defer mu.Unlock()
	for i := 0; i < count; i++ {
		if executed[i] != i {
			t.Fatalf("expected order %d, got %d", i, executed[i])
		}
	}
}

func TestDispatcher_ChatBackpressure(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	chatID := game.ChatID(-100999)
	blocker := make(chan struct{})
	started := make(chan struct{})

	// Enqueue one task that blocks the worker once popped
	d.EnqueueChat(chatID, func(ctx context.Context) {
		close(started)
		<-blocker
	})

	// Wait for worker to pop the first task and start blocking
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatalf("worker did not start in time")
	}

	// Now the lane buffer can be filled with waiting tasks
	for i := 0; i < ChatQueueCapacity; i++ {
		if !d.EnqueueChat(chatID, func(ctx context.Context) {}) {
			close(blocker)
			t.Fatalf("failed to enqueue task %d in buffer", i)
		}
	}

	// One more task should be refused due to backpressure
	refused := d.EnqueueChat(chatID, func(ctx context.Context) {})
	close(blocker)

	if refused {
		t.Errorf("expected task to be refused due to queue saturation")
	}
}

func TestDispatcher_InlineWorkers(t *testing.T) {
	var processed atomic.Int32
	done := make(chan struct{})

	handler := func(ctx context.Context, q *telego.InlineQuery) {
		if processed.Add(1) == 10 {
			close(done)
		}
	}

	d := NewDispatcher(nil, handler)
	defer d.Stop(2 * time.Second)

	for i := 0; i < 10; i++ {
		q := &telego.InlineQuery{ID: "q"}
		if !d.EnqueueInline(q) {
			t.Fatalf("failed to enqueue inline query %d", i)
		}
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for inline queries")
	}

	if processed.Load() != 10 {
		t.Errorf("expected 10 processed queries, got %d", processed.Load())
	}
}

func TestDispatcher_ShutdownDrain(t *testing.T) {
	var executed atomic.Int32

	d := NewDispatcher(nil, nil)

	chatID := game.ChatID(42)
	for i := 0; i < 15; i++ {
		d.EnqueueChat(chatID, func(ctx context.Context) {
			time.Sleep(5 * time.Millisecond)
			executed.Add(1)
		})
	}

	// Stop dispatcher and verify all 15 tasks are drained
	d.Stop(5 * time.Second)

	if executed.Load() != 15 {
		t.Errorf("expected all 15 tasks to be drained on shutdown, got %d", executed.Load())
	}
}

func TestDispatcher_ResetCancelsCurrentAndDiscardsStaleTasks(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)
	chatID := game.ChatID(-200)
	started := make(chan struct{})
	canceled := make(chan struct{})
	fresh := make(chan struct{})
	otherChat := make(chan struct{})
	var stale atomic.Int32

	if !d.EnqueueChat(chatID, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(canceled)
	}) {
		t.Fatal("failed to enqueue blocking task")
	}
	waitDispatchSignal(t, started)
	if !d.EnqueueChat(chatID, func(context.Context) { stale.Add(1) }) {
		t.Fatal("failed to enqueue stale task")
	}
	d.ResetChat(chatID)
	if !d.EnqueueChat(chatID, func(context.Context) { close(fresh) }) {
		t.Fatal("failed to enqueue fresh task")
	}
	// Another chat must keep running while this one resets.
	if !d.EnqueueChat(-208, func(context.Context) { close(otherChat) }) {
		t.Fatal("failed to enqueue other chat")
	}
	waitDispatchSignal(t, canceled)
	waitDispatchSignal(t, fresh)
	waitDispatchSignal(t, otherChat)
	if stale.Load() != 0 {
		t.Fatal("stale task executed after reset")
	}
}

func TestDispatcher_RecoveryBypassesSaturatedChatQueue(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)
	chatID := game.ChatID(-300)
	blocker := make(chan struct{})
	started := make(chan struct{})
	if !d.EnqueueChat(chatID, func(context.Context) { close(started); <-blocker }) {
		t.Fatal("failed to enqueue blocker")
	}
	waitDispatchSignal(t, started)
	for i := 0; i < ChatQueueCapacity; i++ {
		if !d.EnqueueChat(chatID, func(context.Context) {}) {
			close(blocker)
			t.Fatalf("queue saturated early at %d", i)
		}
	}
	recovered := make(chan struct{})
	if !d.EnqueueRecovery(chatID, func(context.Context) { close(recovered) }) {
		close(blocker)
		t.Fatal("recovery queue rejected task")
	}
	waitDispatchSignal(t, recovered)
	close(blocker)
}

func TestDispatcher_RecoversPanicsInEveryWorkerClass(t *testing.T) {
	var inlineCalls atomic.Int32
	inlineDone := make(chan struct{})
	d := NewDispatcher(nil, func(context.Context, *telego.InlineQuery) {
		if inlineCalls.Add(1) == 1 {
			panic("inline boom")
		}
		close(inlineDone)
	})
	defer d.Stop(2 * time.Second)

	chatDone := make(chan struct{})
	d.EnqueueChat(-400, func(context.Context) { panic("chat boom") })
	d.EnqueueChat(-400, func(context.Context) { close(chatDone) })
	d.EnqueueInline(&telego.InlineQuery{ID: "panic"})
	d.EnqueueInline(&telego.InlineQuery{ID: "after"})
	recoveryDone := make(chan struct{})
	d.EnqueueRecovery(-400, func(context.Context) { panic("recovery boom") })
	d.EnqueueRecovery(-400, func(context.Context) { close(recoveryDone) })

	waitDispatchSignal(t, chatDone)
	waitDispatchSignal(t, inlineDone)
	waitDispatchSignal(t, recoveryDone)
}

func TestDispatcher_TaskContextHasDeadline(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	chatID := game.ChatID(-500)
	deadlineFound := make(chan bool, 1)

	d.EnqueueChat(chatID, func(ctx context.Context) {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadlineFound <- false
			return
		}
		remaining := time.Until(deadline)
		deadlineFound <- (remaining > 0 && remaining <= ChatTaskTimeout)
	})

	select {
	case valid := <-deadlineFound:
		if !valid {
			t.Fatalf("expected task context to have a valid deadline bounded by ChatTaskTimeout")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for task to execute")
	}
}

func TestDispatcher_RecoveryTaskContextHasDeadline(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	chatID := game.ChatID(-501)
	deadlineFound := make(chan bool, 1)

	d.EnqueueRecovery(chatID, func(ctx context.Context) {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadlineFound <- false
			return
		}
		remaining := time.Until(deadline)
		deadlineFound <- (remaining > 0 && remaining <= RecoveryTaskTimeout)
	})

	select {
	case valid := <-deadlineFound:
		if !valid {
			t.Fatalf("expected recovery task context to have a valid deadline bounded by RecoveryTaskTimeout")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for recovery task to execute")
	}
}

func waitDispatchSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for dispatcher signal")
	}
}

func TestDispatcher_ManyChatsRunInParallel(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	// Far more chats than the old 8 fixed partitions: every chat must start
	// without waiting for an unrelated chat to finish.
	const chats = 64
	started := make(chan struct{}, chats)
	release := make(chan struct{})
	var done atomic.Int32
	for i := 0; i < chats; i++ {
		chatID := game.ChatID(-1000 - i)
		if !d.EnqueueChat(chatID, func(context.Context) {
			started <- struct{}{}
			<-release
			done.Add(1)
		}) {
			close(release)
			t.Fatalf("failed to enqueue chat %d", i)
		}
	}
	for i := 0; i < chats; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			close(release)
			t.Fatalf("only %d of %d chats started; chats are blocking each other", i, chats)
		}
	}
	close(release)
	waitForDispatchCondition(t, func() bool { return done.Load() == chats })
}

func TestDispatcher_SameChatSerializes(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	chatID := game.ChatID(-2000)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	if !d.EnqueueChat(chatID, func(context.Context) {
		close(firstStarted)
		<-releaseFirst
	}) {
		t.Fatal("failed to enqueue first task")
	}
	waitDispatchSignal(t, firstStarted)
	if !d.EnqueueChat(chatID, func(context.Context) { close(secondStarted) }) {
		t.Fatal("failed to enqueue second task")
	}
	select {
	case <-secondStarted:
		t.Fatal("second task started while first was still running in the same chat")
	case <-time.After(150 * time.Millisecond):
	}
	close(releaseFirst)
	waitDispatchSignal(t, secondStarted)
}

func TestDispatcher_GlobalChatConcurrencyCap(t *testing.T) {
	limits := defaultDispatcherLimits()
	limits.chatConcurrent = 2
	d := newDispatcher(nil, nil, limits)
	defer d.Stop(2 * time.Second)

	started := make(chan struct{}, 8)
	release := make(chan struct{})
	var done atomic.Int32
	for i := 0; i < 8; i++ {
		chatID := game.ChatID(-3000 - i)
		if !d.EnqueueChat(chatID, func(context.Context) {
			started <- struct{}{}
			<-release
			done.Add(1)
		}) {
			close(release)
			t.Fatalf("failed to enqueue chat %d", i)
		}
	}
	waitDispatchSignal(t, started)
	waitDispatchSignal(t, started)
	select {
	case <-started:
		close(release)
		t.Fatal("more than the global cap of chat tasks ran at once")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	waitForDispatchCondition(t, func() bool { return done.Load() == 8 })
}

func TestDispatcher_GlobalChatInSystemCap(t *testing.T) {
	limits := defaultDispatcherLimits()
	limits.chatInSystem = 3
	d := newDispatcher(nil, nil, limits)
	defer d.Stop(2 * time.Second)

	release := make(chan struct{})
	started := make(chan struct{})
	if !d.EnqueueChat(-4000, func(context.Context) { close(started); <-release }) {
		t.Fatal("failed to enqueue running task")
	}
	waitDispatchSignal(t, started)
	if !d.EnqueueChat(-4000, func(context.Context) {}) {
		close(release)
		t.Fatal("failed to enqueue queued task")
	}
	if !d.EnqueueChat(-4001, func(context.Context) {}) {
		close(release)
		t.Fatal("failed to enqueue other chat task")
	}
	if d.EnqueueChat(-4002, func(context.Context) {}) {
		close(release)
		t.Fatal("expected rejection at the global in-system cap")
	}
	close(release)
}

func TestDispatcher_InlineQueriesRunInParallel(t *testing.T) {
	// Far more than the old 4 inline workers.
	const queries = 64
	started := make(chan struct{}, queries)
	release := make(chan struct{})
	var done atomic.Int32
	d := NewDispatcher(nil, func(context.Context, *telego.InlineQuery) {
		started <- struct{}{}
		<-release
		done.Add(1)
	})
	defer d.Stop(2 * time.Second)

	for i := 0; i < queries; i++ {
		if !d.EnqueueInline(&telego.InlineQuery{ID: "q"}) {
			close(release)
			t.Fatalf("failed to enqueue inline query %d", i)
		}
	}
	for i := 0; i < queries; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			close(release)
			t.Fatalf("only %d of %d inline queries started", i, queries)
		}
	}
	close(release)
	waitForDispatchCondition(t, func() bool { return done.Load() == queries })
}

func TestDispatcher_InlineSaturation(t *testing.T) {
	limits := defaultDispatcherLimits()
	limits.inlineConcurrent = 1
	limits.inlineInSystem = 2
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	d := newDispatcher(nil, func(context.Context, *telego.InlineQuery) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
	}, limits)
	defer d.Stop(2 * time.Second)

	if !d.EnqueueInline(&telego.InlineQuery{ID: "1"}) {
		t.Fatal("failed to enqueue first inline query")
	}
	waitDispatchSignal(t, started)
	if !d.EnqueueInline(&telego.InlineQuery{ID: "2"}) {
		close(release)
		t.Fatal("failed to enqueue waiting inline query")
	}
	if d.EnqueueInline(&telego.InlineQuery{ID: "3"}) {
		close(release)
		t.Fatal("expected rejection at the inline in-system cap")
	}
	close(release)
}

func TestDispatcher_InlineQueryTimesOutWaiting(t *testing.T) {
	limits := defaultDispatcherLimits()
	limits.inlineConcurrent = 1
	limits.inlineTimeout = 50 * time.Millisecond
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	d := newDispatcher(nil, func(context.Context, *telego.InlineQuery) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
	}, limits)
	defer d.Stop(2 * time.Second)

	if !d.EnqueueInline(&telego.InlineQuery{ID: "slow"}) {
		t.Fatal("failed to enqueue first inline query")
	}
	waitDispatchSignal(t, started)
	if !d.EnqueueInline(&telego.InlineQuery{ID: "stale"}) {
		close(release)
		t.Fatal("failed to enqueue second inline query")
	}
	// The second query must be dropped by its timeout instead of running
	// late once the slot frees.
	time.Sleep(200 * time.Millisecond)
	close(release)
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("expected stale inline query to be dropped, handler ran %d times", calls.Load())
	}
}

func TestDispatcher_LaneRemovedWhenIdle(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)

	done := make(chan struct{})
	if !d.EnqueueChat(-5000, func(context.Context) { close(done) }) {
		t.Fatal("failed to enqueue task")
	}
	waitDispatchSignal(t, done)
	waitForDispatchCondition(t, func() bool { return d.chatLaneCount() == 0 })

	// A later task for the same chat recreates the lane and works.
	doneAgain := make(chan struct{})
	if !d.EnqueueChat(-5000, func(context.Context) { close(doneAgain) }) {
		t.Fatal("failed to enqueue task after lane removal")
	}
	waitDispatchSignal(t, doneAgain)
	waitForDispatchCondition(t, func() bool { return d.chatLaneCount() == 0 })
}

func TestDispatcher_ResetFreshLaneBypassesStuckTask(t *testing.T) {
	d := NewDispatcher(nil, nil)
	defer d.Stop(2 * time.Second)
	chatID := game.ChatID(-6000)

	started := make(chan struct{})
	releaseOld := make(chan struct{})
	var stale atomic.Int32
	// The old task ignores its context entirely, like a stuck API call.
	if !d.EnqueueChat(chatID, func(context.Context) {
		close(started)
		<-releaseOld
	}) {
		t.Fatal("failed to enqueue stuck task")
	}
	waitDispatchSignal(t, started)
	if !d.EnqueueChat(chatID, func(context.Context) { stale.Add(1) }) {
		t.Fatal("failed to enqueue stale task")
	}
	d.ResetChat(chatID)

	fresh := make(chan struct{})
	if !d.EnqueueChat(chatID, func(context.Context) { close(fresh) }) {
		t.Fatal("failed to enqueue fresh task")
	}
	// Fresh work must not wait for the stuck task of the old generation.
	waitDispatchSignal(t, fresh)

	close(releaseOld)
	waitForDispatchCondition(t, func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.chatInSystem == 0 && len(d.lanes) == 0
	})
	if stale.Load() != 0 {
		t.Fatal("stale task executed after reset")
	}
}

func TestDispatcher_StopRejectsNewWork(t *testing.T) {
	d := NewDispatcher(nil, func(context.Context, *telego.InlineQuery) {})
	d.Stop(2 * time.Second)

	if d.EnqueueChat(-7000, func(context.Context) {}) {
		t.Error("chat work admitted after Stop")
	}
	if d.EnqueueInline(&telego.InlineQuery{ID: "late"}) {
		t.Error("inline work admitted after Stop")
	}
	if d.EnqueueRead(-7000, func(context.Context) {}) {
		t.Error("read work admitted after Stop")
	}
	if d.EnqueueRecovery(-7000, func(context.Context) {}) {
		t.Error("recovery work admitted after Stop")
	}
	// Stop is idempotent.
	d.Stop(time.Second)
}

func waitForDispatchCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for dispatcher condition")
}
