package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/mymmrac/telego"
)

const (
	// ChatQueueCapacity bounds the tasks waiting in one chat's lane. The
	// running task does not count against it.
	ChatQueueCapacity = 128
	// ChatMaxConcurrent bounds chat tasks executing at the same time across
	// all chats. A task only takes a slot when it reaches the head of its
	// lane, so waiting in line never consumes execution capacity. The value
	// is far above the number of groups expected to act in the same instant;
	// it exists as a safety valve against bursts, not as the normal limit.
	ChatMaxConcurrent = 128
	// ChatMaxInSystem bounds admitted chat tasks (queued, waiting for a
	// slot, or running) across all chats, so memory stays bounded no matter
	// how many chats show up at once.
	ChatMaxInSystem = 8192
	// InlineMaxConcurrent bounds inline queries being answered at the same
	// time. Inline queries carry no chat context, so they run in parallel
	// instead of joining a chat lane.
	InlineMaxConcurrent = 256
	// InlineMaxInSystem bounds admitted inline queries (waiting or running).
	InlineMaxInSystem = 1024

	RecoveryWorkerCount   = 2
	RecoveryQueueCapacity = 32
	ReadWorkerCount       = 4
	ReadQueueCapacity     = 128

	ChatTaskTimeout     = 20 * time.Second
	InlineTaskTimeout   = 10 * time.Second
	RecoveryTaskTimeout = 15 * time.Second
	ReadTaskTimeout     = 30 * time.Second
)

type chatTask struct {
	chatID   game.ChatID
	fn       func(ctx context.Context)
	queuedAt time.Time
}

type recoveryTask struct {
	chatID game.ChatID
	fn     func(ctx context.Context)
}

// chatLane is the serial FIFO queue of a single chat. It is created on
// demand by the first admitted task and removed from the dispatcher once
// its last task finishes, so idle chats leave nothing behind. A lane
// superseded by ResetChat keeps draining only to discard its queued tasks;
// fresh work goes to a new lane and never waits for the old one.
type chatLane struct {
	chatID     game.ChatID
	generation uint64
	ctx        context.Context
	cancel     context.CancelFunc
	queue      chan chatTask
	// users counts admitted tasks that have not finished yet (queued,
	// waiting for an execution slot, or running). Guarded by Dispatcher.mu.
	users int
	// superseded is set by ResetChat. Guarded by Dispatcher.mu.
	superseded bool
}

// dispatcherLimits carries the concurrency bounds so tests can shrink them.
type dispatcherLimits struct {
	chatConcurrent   int
	chatInSystem     int
	inlineConcurrent int
	inlineInSystem   int
	chatTaskTimeout  time.Duration
	inlineTimeout    time.Duration
}

func defaultDispatcherLimits() dispatcherLimits {
	return dispatcherLimits{
		chatConcurrent:   ChatMaxConcurrent,
		chatInSystem:     ChatMaxInSystem,
		inlineConcurrent: InlineMaxConcurrent,
		inlineInSystem:   InlineMaxInSystem,
		chatTaskTimeout:  ChatTaskTimeout,
		inlineTimeout:    InlineTaskTimeout,
	}
}

// Dispatcher manages concurrency for Telegram updates.
//
// Chat work runs on a per-chat lane: tasks for the same chat execute one at
// a time in arrival order, while different chats run in parallel up to a
// generous global cap. Inline queries have no chat to serialize against and
// run in parallel under their own cap. Read-only work (/stats) and recovery
// work (/reset) keep small dedicated pools so they can neither block nor be
// blocked by gameplay. Every admission is bounded; saturated queues reject
// work instead of growing without limit.
type Dispatcher struct {
	logger        *slog.Logger
	inlineHandler func(ctx context.Context, query *telego.InlineQuery)
	recoveryQueue chan recoveryTask
	readQueue     chan chatTask
	limits        dispatcherLimits

	chatSem   chan struct{}
	inlineSem chan struct{}

	// mu guards lanes, stopped, the in-system counters and lane fields.
	// Admission (including every workersWg.Add for lane and inline
	// goroutines) happens under mu gated by stopped, and Stop flips stopped
	// under mu before waiting, so no Add can race the Wait in Stop and no
	// send can race the channel closes there.
	mu             sync.Mutex
	lanes          map[game.ChatID]*chatLane
	laneSeq        uint64
	stopped        bool
	chatInSystem   int
	inlineInSystem int

	ctx    context.Context
	cancel context.CancelFunc

	workersWg sync.WaitGroup
	stopOnce  sync.Once
}

func NewDispatcher(logger *slog.Logger, inlineHandler func(ctx context.Context, query *telego.InlineQuery)) *Dispatcher {
	return newDispatcher(logger, inlineHandler, defaultDispatcherLimits())
}

func newDispatcher(logger *slog.Logger, inlineHandler func(ctx context.Context, query *telego.InlineQuery), limits dispatcherLimits) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	defaults := defaultDispatcherLimits()
	if limits.chatConcurrent <= 0 {
		limits.chatConcurrent = defaults.chatConcurrent
	}
	if limits.chatInSystem <= 0 {
		limits.chatInSystem = defaults.chatInSystem
	}
	if limits.inlineConcurrent <= 0 {
		limits.inlineConcurrent = defaults.inlineConcurrent
	}
	if limits.inlineInSystem <= 0 {
		limits.inlineInSystem = defaults.inlineInSystem
	}
	if limits.chatTaskTimeout <= 0 {
		limits.chatTaskTimeout = defaults.chatTaskTimeout
	}
	if limits.inlineTimeout <= 0 {
		limits.inlineTimeout = defaults.inlineTimeout
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &Dispatcher{
		logger:        logger,
		inlineHandler: inlineHandler,
		recoveryQueue: make(chan recoveryTask, RecoveryQueueCapacity),
		readQueue:     make(chan chatTask, ReadQueueCapacity),
		limits:        limits,
		chatSem:       make(chan struct{}, limits.chatConcurrent),
		inlineSem:     make(chan struct{}, limits.inlineConcurrent),
		lanes:         make(map[game.ChatID]*chatLane),
		ctx:           ctx,
		cancel:        cancel,
	}
	d.start()
	return d
}

// start launches the fixed read and recovery pools. Chat lanes and inline
// queries spawn their goroutines on demand instead.
func (d *Dispatcher) start() {
	for i := 0; i < ReadWorkerCount; i++ {
		workerID := i
		d.workersWg.Add(1)
		go func() {
			defer d.workersWg.Done()
			for task := range d.readQueue {
				if wait := time.Since(task.queuedAt); wait > 200*time.Millisecond {
					d.logger.Warn("slow read queue wait",
						"chat_id", task.chatID, "wait_ms", wait.Milliseconds())
				}
				taskCtx, cancel := context.WithTimeout(d.ctx, ReadTaskTimeout)
				d.runSafely("read", task.chatID, func() { task.fn(taskCtx) })
				cancel()
			}
		}()
		d.logger.Debug("started read worker", "worker_id", workerID)
	}

	for i := 0; i < RecoveryWorkerCount; i++ {
		workerID := i
		d.workersWg.Add(1)
		go func() {
			defer d.workersWg.Done()
			for task := range d.recoveryQueue {
				taskCtx, cancel := context.WithTimeout(d.ctx, RecoveryTaskTimeout)
				d.runSafely("recovery", task.chatID, func() { task.fn(taskCtx) })
				cancel()
			}
		}()
		d.logger.Debug("started recovery worker", "worker_id", workerID)
	}
}

func (d *Dispatcher) runSafely(kind string, chatID game.ChatID, fn func()) {
	defer func() {
		if recovered := recover(); recovered != nil {
			d.logger.Error("recovered worker panic",
				"worker_kind", kind,
				"chat_id", chatID,
				"panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()),
			)
		}
	}()
	fn()
}

// EnqueueChat attempts to schedule work for a specific chat on that chat's
// lane. It returns false when the dispatcher is stopping, the chat's lane
// already holds ChatQueueCapacity waiting tasks, or the global in-system
// bound is reached, without executing the action. Callers turn a false into
// backpressure (webhook 503, dedupe release) exactly as before.
func (d *Dispatcher) EnqueueChat(chatID game.ChatID, fn func(ctx context.Context)) bool {
	if fn == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false
	}
	if d.chatInSystem >= d.limits.chatInSystem {
		d.logger.Warn("chat work saturated globally, dropping task", "chat_id", chatID, "in_system", d.chatInSystem)
		return false
	}
	lane, ok := d.lanes[chatID]
	created := false
	if !ok {
		d.laneSeq++
		laneCtx, laneCancel := context.WithCancel(d.ctx)
		lane = &chatLane{
			chatID:     chatID,
			generation: d.laneSeq,
			ctx:        laneCtx,
			cancel:     laneCancel,
			queue:      make(chan chatTask, ChatQueueCapacity),
		}
		d.lanes[chatID] = lane
		created = true
	}
	task := chatTask{chatID: chatID, fn: fn, queuedAt: time.Now()}
	select {
	case lane.queue <- task:
	default:
		if created {
			// Unreachable with a fresh empty queue, but never leave a
			// lane with no users behind.
			delete(d.lanes, chatID)
			lane.cancel()
		}
		d.logger.Warn("chat lane saturated, dropping task", "chat_id", chatID, "generation", lane.generation)
		return false
	}
	// Count the task before releasing mu: the lane goroutine may finish it
	// immediately, and its bookkeeping must observe this increment.
	lane.users++
	d.chatInSystem++
	if created {
		d.workersWg.Add(1)
		go d.runLane(lane)
	}
	return true
}

// runLane drains one chat lane serially and removes it once idle.
func (d *Dispatcher) runLane(lane *chatLane) {
	defer d.workersWg.Done()
	for {
		task := <-lane.queue
		d.runChatTask(lane, task)

		d.mu.Lock()
		lane.users--
		d.chatInSystem--
		idle := lane.users == 0
		if idle {
			// users == 0 under mu means no queued or running task and no
			// admission in flight, so removing the lane cannot orphan
			// work. A superseded lane is no longer in the map; the
			// identity check keeps a fresh lane for the same chat safe.
			if d.lanes[lane.chatID] == lane {
				delete(d.lanes, lane.chatID)
			}
			lane.cancel()
		}
		d.mu.Unlock()
		if idle {
			return
		}
	}
}

func (d *Dispatcher) runChatTask(lane *chatLane, task chatTask) {
	if d.laneSuperseded(lane) {
		d.logger.Debug("discarded stale chat task", "chat_id", lane.chatID, "generation", lane.generation)
		return
	}
	// Take an execution slot only now, at the head of the lane, so tasks
	// waiting their turn in other lanes do not consume capacity.
	d.chatSem <- struct{}{}
	defer func() { <-d.chatSem }()
	// A reset may have landed while this task waited for a slot.
	if d.laneSuperseded(lane) {
		d.logger.Debug("discarded stale chat task", "chat_id", lane.chatID, "generation", lane.generation)
		return
	}
	taskCtx, cancel := context.WithTimeout(lane.ctx, d.limits.chatTaskTimeout)
	defer cancel()
	d.runSafely("chat", task.chatID, func() { task.fn(taskCtx) })
}

func (d *Dispatcher) laneSuperseded(lane *chatLane) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return lane.superseded
}

// chatLaneCount reports how many chat lanes currently exist. Test helper.
func (d *Dispatcher) chatLaneCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.lanes)
}

// ResetChat retires the chat's current lane: its context is canceled so a
// running task can stop cooperatively, queued tasks are discarded instead
// of executing, and the next admitted task starts a fresh lane that does
// not wait for the retired one. Other chats are untouched. It returns the
// retired lane's generation, or 0 when the chat had no lane.
func (d *Dispatcher) ResetChat(chatID game.ChatID) uint64 {
	d.mu.Lock()
	lane, ok := d.lanes[chatID]
	if !ok {
		d.mu.Unlock()
		d.logger.Info("chat execution generation reset", "chat_id", chatID, "generation", 0)
		return 0
	}
	lane.superseded = true
	delete(d.lanes, chatID)
	generation := lane.generation
	cancel := lane.cancel
	d.mu.Unlock()

	cancel()
	d.logger.Info("chat execution generation reset", "chat_id", chatID, "generation", generation)
	return generation
}

// EnqueueInline attempts to schedule an inline query. Queries run in
// parallel up to InlineMaxConcurrent; admission is bounded by
// InlineMaxInSystem and each query carries a timeout covering both the
// wait for a slot and the handler itself, so a stale query is dropped
// instead of answering late. Returns false when saturated or stopping.
func (d *Dispatcher) EnqueueInline(query *telego.InlineQuery) bool {
	if query == nil {
		return false
	}
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		d.logger.Warn("inline query dropped, dispatcher stopping", "query_id", query.ID, "user_id", query.From.ID)
		return false
	}
	if d.inlineInSystem >= d.limits.inlineInSystem {
		d.mu.Unlock()
		d.logger.Warn("inline work saturated, dropping query", "query_id", query.ID, "user_id", query.From.ID)
		return false
	}
	d.inlineInSystem++
	d.workersWg.Add(1)
	d.mu.Unlock()

	go d.runInline(query)
	return true
}

func (d *Dispatcher) runInline(query *telego.InlineQuery) {
	defer d.workersWg.Done()
	defer func() {
		d.mu.Lock()
		d.inlineInSystem--
		d.mu.Unlock()
	}()

	started := time.Now()
	ctx, cancel := context.WithTimeout(d.ctx, d.limits.inlineTimeout)
	defer cancel()
	select {
	case d.inlineSem <- struct{}{}:
		defer func() { <-d.inlineSem }()
	case <-ctx.Done():
		d.logger.Warn("dropped inline query before execution, wait timed out",
			"query_id", query.ID, "user_id", query.From.ID,
			"waited_ms", time.Since(started).Milliseconds())
		return
	}
	if d.inlineHandler != nil {
		d.runSafely("inline", 0, func() { d.inlineHandler(ctx, query) })
	}
}

// EnqueueRecovery schedules administrative recovery independently from the
// chat lanes, so it remains available when a chat lane is saturated.
func (d *Dispatcher) EnqueueRecovery(chatID game.ChatID, fn func(ctx context.Context)) bool {
	if fn == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false
	}
	select {
	case d.recoveryQueue <- recoveryTask{chatID: chatID, fn: fn}:
		return true
	default:
		d.logger.Warn("recovery queue saturated, dropping task", "chat_id", chatID)
		return false
	}
}

// EnqueueRead schedules read-only work (currently /stats) away from the chat
// lanes, so a slow image upload never holds up gameplay in the same group.
func (d *Dispatcher) EnqueueRead(chatID game.ChatID, fn func(ctx context.Context)) bool {
	if fn == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false
	}
	select {
	case d.readQueue <- chatTask{chatID: chatID, fn: fn, queuedAt: time.Now()}:
		return true
	default:
		d.logger.Warn("read queue saturated, dropping task", "chat_id", chatID)
		return false
	}
}

// Stop rejects new work, cancels the dispatcher context, and drains
// admitted work up to timeout. Chat tasks already admitted still execute
// (with a canceled context, as before); inline queries still waiting for a
// slot are dropped. Stop is idempotent.
func (d *Dispatcher) Stop(timeout time.Duration) {
	d.stopOnce.Do(func() {
		d.mu.Lock()
		d.stopped = true
		d.mu.Unlock()

		d.cancel()
		// Admission sends happen under mu gated by stopped, so closing
		// here cannot race a send.
		close(d.readQueue)
		close(d.recoveryQueue)

		done := make(chan struct{})
		go func() {
			d.workersWg.Wait()
			close(done)
		}()

		select {
		case <-done:
			d.logger.Info("all dispatch workers drained cleanly")
		case <-time.After(timeout):
			d.logger.Warn("dispatch workers drain timed out", "timeout", timeout)
		}
	})
}
