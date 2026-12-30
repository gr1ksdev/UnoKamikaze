package game

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

// The lock order is entry.mu -> indexMu. Lookup releases indexMu before waiting
// for entry.mu. No engine operation, ID generation, factory or I/O under indexMu.
type manager struct {
	indexMu        sync.RWMutex
	pendingResults map[uno.GameID]ranking.Result
	byID           map[uno.GameID]indexRecord
	byChat         map[ChatID]uno.GameID
	byPlayer       map[uno.PlayerID]map[uno.GameID]struct{}
	history        []uno.GameID
	historyLimit   int
	policy         TurnPolicy
	newID          func() (uno.GameID, error)
	newGame        func(uno.GameID, uno.Rules) (*uno.Game, error)
}

type indexRecord struct {
	entry   *managedGame
	summary GameSummary // accessed only under indexMu
}

type managedGame struct {
	events       []ConfirmedEvent
	mu           sync.Mutex
	kind         GameKind
	startedAt    time.Time
	participants map[uno.PlayerID]participantHistory
	engine       *uno.Game // unique runtime owner; nil once closed
	chatID       ChatID
	chatName     string
	creatorID    uno.PlayerID
	ownerID      uno.PlayerID
	groupConfig  groups.Snapshot
	locked       bool // session admission policy, guarded by mu
	turnStarted  time.Time
	skipCount    map[uno.PlayerID]int // skips charged to each player, guarded by mu
	final        *PublicGameView      // public projection only, accessed under mu
	reset        bool
}

func newManager(limit int, policy TurnPolicy) *manager {
	return &manager{
		pendingResults: make(map[uno.GameID]ranking.Result), byID: make(map[uno.GameID]indexRecord), byChat: make(map[ChatID]uno.GameID),
		byPlayer: make(map[uno.PlayerID]map[uno.GameID]struct{}), historyLimit: limit, policy: policy,
		newID:   randomID,
		newGame: func(id uno.GameID, rules uno.Rules) (*uno.Game, error) { return uno.NewGame(id, rules) },
	}
}

func (m *manager) recordSkip(entry *managedGame, id uno.PlayerID) {
	if entry.skipCount == nil {
		entry.skipCount = make(map[uno.PlayerID]int)
	}
	entry.skipCount[id]++
}

func (m *manager) clearSkip(entry *managedGame, id uno.PlayerID) {
	delete(entry.skipCount, id)
}

func randomID() (uno.GameID, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate game ID: %w", err)
	}
	return uno.GameID(hex.EncodeToString(raw[:])), nil
}

func (m *manager) create(ctx context.Context, actor Actor, req CreateRequest) (Outcome, error) {
	id, err := m.newID()
	if err != nil {
		return Outcome{}, err
	}
	if id == "" {
		return Outcome{}, ErrInvalidArgument
	}
	engine, err := m.newGame(id, req.Rules)
	if err != nil {
		return Outcome{}, err
	}
	kind := req.Kind
	if kind == "" {
		kind = KindGroup
	}
	entry := &managedGame{groupConfig: req.GroupConfig, engine: engine, kind: kind, chatID: actor.ChatID, chatName: req.ChatName, creatorID: actor.PlayerID, ownerID: actor.PlayerID, turnStarted: time.Now()}
	view := publicView(entry, engine.Snapshot())
	// Entry is still private to this call. Creation publishes only an empty lobby.
	if !req.ReplaceLobby {
		m.indexMu.Lock()
		defer m.indexMu.Unlock()
		if err := ctx.Err(); err != nil {
			return Outcome{}, err
		}
		if _, exists := m.byChat[actor.ChatID]; exists {
			return Outcome{}, ErrChatOccupied
		}
		if _, exists := m.byID[id]; exists {
			return Outcome{}, ErrIDConflict
		}
		m.byID[id] = indexRecord{entry: entry, summary: view.summary()}
		m.byChat[actor.ChatID] = id
		return Outcome{View: view}, nil
	}

	for {
		if err := ctx.Err(); err != nil {
			return Outcome{}, err
		}
		m.indexMu.RLock()
		activeID, hasActive := m.byChat[actor.ChatID]
		record := m.byID[activeID]
		m.indexMu.RUnlock()

		if !hasActive {
			m.indexMu.Lock()
			if _, appeared := m.byChat[actor.ChatID]; appeared {
				m.indexMu.Unlock()
				continue
			}
			if _, exists := m.byID[id]; exists {
				m.indexMu.Unlock()
				return Outcome{}, ErrIDConflict
			}
			m.byID[id] = indexRecord{entry: entry, summary: view.summary()}
			m.byChat[actor.ChatID] = id
			m.indexMu.Unlock()
			return Outcome{View: view}, nil
		}

		oldEntry := record.entry
		if oldEntry == nil {
			m.indexMu.Lock()
			if currentID, ok := m.byChat[actor.ChatID]; !ok || currentID != activeID {
				m.indexMu.Unlock()
				continue
			}
			delete(m.byChat, actor.ChatID)
			m.indexMu.Unlock()
			continue
		}

		if !lockMutexContext(ctx, &oldEntry.mu) {
			return Outcome{}, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			oldEntry.mu.Unlock()
			return Outcome{}, err
		}

		if oldEntry.engine == nil || oldEntry.engine.Snapshot().Phase != uno.Lobby {
			oldEntry.mu.Unlock()
			return Outcome{}, ErrChatOccupied
		}

		m.indexMu.Lock()
		currentID, stillActive := m.byChat[actor.ChatID]
		if !stillActive || currentID != activeID {
			m.indexMu.Unlock()
			oldEntry.mu.Unlock()
			continue
		}

		if oldEntry.engine == nil || oldEntry.engine.Snapshot().Phase != uno.Lobby {
			m.indexMu.Unlock()
			oldEntry.mu.Unlock()
			return Outcome{}, ErrChatOccupied
		}

		oldSnapshot := oldEntry.engine.Snapshot()
		for _, p := range oldSnapshot.Players {
			if games := m.byPlayer[p.ID]; games != nil {
				delete(games, activeID)
				if len(games) == 0 {
					delete(m.byPlayer, p.ID)
				}
			}
		}

		oldEntry.reset = true
		oldEntry.engine = nil
		oldEntry.final = nil
		oldEntry.ownerID = 0
		oldEntry.turnStarted = time.Time{}

		delete(m.byID, activeID)
		m.history = slices.DeleteFunc(m.history, func(hID uno.GameID) bool {
			return hID == activeID
		})

		if _, exists := m.byID[id]; exists {
			delete(m.byChat, actor.ChatID)
			m.indexMu.Unlock()
			oldEntry.mu.Unlock()
			return Outcome{}, ErrIDConflict
		}
		m.byID[id] = indexRecord{entry: entry, summary: view.summary()}
		m.byChat[actor.ChatID] = id

		m.indexMu.Unlock()
		oldEntry.mu.Unlock()

		return Outcome{View: view, ReplacedGameID: activeID}, nil
	}
}

// lockGame returns a locked entry. Caller must unlock it. Already acquired
// references remain safe even if their closed summary is subsequently evicted.
func (m *manager) lockGame(ctx context.Context, id uno.GameID) (*managedGame, error) {
	m.indexMu.RLock()
	record, ok := m.byID[id]
	m.indexMu.RUnlock()
	if !ok {
		return nil, ErrGameNotFound
	}
	entry := record.entry
	entry.mu.Lock()
	if entry.reset {
		entry.mu.Unlock()
		return nil, ErrGameReset
	}
	if err := ctx.Err(); err != nil {
		entry.mu.Unlock()
		return nil, err
	}
	return entry, nil
}

// publish completes every successful engine action while the caller holds
// entry.mu. No cancellation checks after Apply: an accepted action must publish.
func (m *manager) publish(entry *managedGame, before, after uno.State, result uno.Result) Outcome {
	observeLifecycle(entry, before, after, result.Events)
	if after.Phase == uno.Finished {
		entry.turnStarted = time.Time{}
	} else if before.CurrentPlayerID != after.CurrentPlayerID || before.Phase != after.Phase {
		entry.turnStarted = time.Now()
	}
	for i, event := range result.Events {
		entry.events = append(entry.events, ConfirmedEvent{ID: fmt.Sprintf("%d:%d", result.Revision, i), Revision: result.Revision, Event: event})
	}
	if len(entry.events) > 128 {
		entry.events = slices.Clone(entry.events[len(entry.events)-128:])
	}
	transferOwner(entry, before, after)
	view := publicView(entry, after)
	completed := finalResult(entry, after)
	if view.Closed {
		final := view.clone()
		entry.final = &final
		entry.engine = nil // discard hands and full runtime on closure
	}
	m.indexMu.Lock()
	defer m.indexMu.Unlock()
	// At most ten registered players per game. These maps are routing projections.
	for _, p := range before.Players {
		if games := m.byPlayer[p.ID]; games != nil {
			delete(games, after.ID)
			if len(games) == 0 {
				delete(m.byPlayer, p.ID)
			}
		}
	}
	if !view.Closed {
		for _, p := range after.Players {
			if p.Status != uno.Playing {
				continue
			}
			if m.byPlayer[p.ID] == nil {
				m.byPlayer[p.ID] = make(map[uno.GameID]struct{})
			}
			m.byPlayer[p.ID][after.ID] = struct{}{}
		}
	}
	if completed != nil {
		m.pendingResults[after.ID] = completed.Clone()
	}
	m.byID[after.ID] = indexRecord{entry: entry, summary: view.summary()}
	if view.Closed {
		{
			delete(m.byChat, entry.chatID)
		}
		m.history = append(m.history, after.ID)
		if len(m.history) > m.historyLimit {
			delete(m.byID, m.history[0])
			m.history = slices.Delete(m.history, 0, 1)
		}
	}
	return Outcome{View: view, Events: slices.Clone(result.Events), Completed: completed}
}

func transferOwner(entry *managedGame, before, after uno.State) {
	if after.Phase == uno.Finished {
		entry.ownerID = 0
		return
	}
	wasActive, isActive := false, false
	for _, p := range before.Players {
		if p.ID == entry.ownerID {
			wasActive = p.Status == uno.Playing
		}
	}
	for _, p := range after.Players {
		if p.ID == entry.ownerID {
			isActive = p.Status == uno.Playing
		}
	}
	if !wasActive || isActive || len(after.Order) == 0 {
		return
	}
	if after.CurrentPlayerID != 0 {
		entry.ownerID = after.CurrentPlayerID
	} else {
		entry.ownerID = after.Order[0]
	}
}

func (m *manager) findChat(ctx context.Context, chat ChatID) (GameSummary, error) {
	m.indexMu.RLock()
	defer m.indexMu.RUnlock()
	if err := ctx.Err(); err != nil {
		return GameSummary{}, err
	}
	id, ok := m.byChat[chat]
	if !ok {
		return GameSummary{}, ErrNoActiveGame
	}
	return m.byID[id].summary, nil
}

func (m *manager) resetChat(ctx context.Context, actor Actor) (ResetResult, error) {
	for {
		if err := ctx.Err(); err != nil {
			return ResetResult{}, err
		}
		m.indexMu.RLock()
		activeID, hasActive := m.byChat[actor.ChatID]
		record := m.byID[activeID]
		m.indexMu.RUnlock()

		if !hasActive {
			if !actor.ChatAdmin {
				return ResetResult{}, ErrForbidden
			}
			m.indexMu.Lock()
			if _, appeared := m.byChat[actor.ChatID]; appeared {
				m.indexMu.Unlock()
				continue
			}
			result := m.purgeChatLocked(actor.ChatID, "")
			m.indexMu.Unlock()
			return result, nil
		}
		if record.entry == nil {
			if !actor.ChatAdmin {
				return ResetResult{}, ErrForbidden
			}
			m.indexMu.Lock()
			if currentID, ok := m.byChat[actor.ChatID]; !ok || currentID != activeID {
				m.indexMu.Unlock()
				continue
			}
			result := m.purgeChatLocked(actor.ChatID, activeID)
			m.indexMu.Unlock()
			return result, nil
		}

		entry := record.entry
		if !lockMutexContext(ctx, &entry.mu) {
			return ResetResult{}, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			entry.mu.Unlock()
			return ResetResult{}, err
		}
		if !actor.ChatAdmin && actor.PlayerID != entry.ownerID {
			entry.mu.Unlock()
			return ResetResult{}, ErrForbidden
		}

		m.indexMu.Lock()
		currentID, stillActive := m.byChat[actor.ChatID]
		if !stillActive || currentID != activeID {
			m.indexMu.Unlock()
			entry.mu.Unlock()
			continue
		}
		result := m.purgeChatLocked(actor.ChatID, activeID)
		entry.reset = true
		entry.engine = nil
		entry.final = nil
		entry.ownerID = 0
		entry.turnStarted = time.Time{}
		m.indexMu.Unlock()
		entry.mu.Unlock()
		return result, nil
	}
}

func lockMutexContext(ctx context.Context, mu *sync.Mutex) bool {
	for {
		if mu.TryLock() {
			return true
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return false
		case <-timer.C:
		}
	}
}

// purgeChatLocked removes active and retained state for one chat. indexMu must
// be held for writing. The active entry itself is tombstoned by resetChat.
func (m *manager) purgeChatLocked(chatID ChatID, activeID uno.GameID) ResetResult {
	removed := make(map[uno.GameID]struct{})
	result := ResetResult{RemovedActive: activeID != ""}
	for id, record := range m.byID {
		if record.summary.ChatID != chatID {
			continue
		}
		removed[id] = struct{}{}
		result.GameIDs = append(result.GameIDs, id)
		if id != activeID {
			result.RemovedHistory++
		}
		delete(m.byID, id)
	}
	delete(m.byChat, chatID)
	for playerID, games := range m.byPlayer {
		for id := range removed {
			delete(games, id)
		}
		if len(games) == 0 {
			delete(m.byPlayer, playerID)
		}
	}
	m.history = slices.DeleteFunc(m.history, func(id uno.GameID) bool {
		_, ok := removed[id]
		return ok
	})
	slices.Sort(result.GameIDs)
	return result
}

func (m *manager) findPlayer(ctx context.Context, id uno.PlayerID) ([]GameSummary, error) {
	m.indexMu.RLock()
	if err := ctx.Err(); err != nil {
		m.indexMu.RUnlock()
		return nil, err
	}
	games := m.byPlayer[id]
	result := make([]GameSummary, 0, len(games))
	for gameID := range games {
		result = append(result, m.byID[gameID].summary)
	}
	m.indexMu.RUnlock()
	slices.SortFunc(result, func(a, b GameSummary) int {
		if a.ChatID < b.ChatID {
			return -1
		}
		if a.ChatID > b.ChatID {
			return 1
		}
		if a.GameID < b.GameID {
			return -1
		}
		if a.GameID > b.GameID {
			return 1
		}
		return 0
	})
	return result, nil
}

func (m *manager) expiredTurns(ctx context.Context, timeout time.Duration, now time.Time) []ExpiredTurn {
	m.indexMu.RLock()
	entries := make([]*managedGame, 0, len(m.byID))
	for _, record := range m.byID {
		entries = append(entries, record.entry)
	}
	m.indexMu.RUnlock()
	results := make([]ExpiredTurn, 0)
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		entry.mu.Lock()
		if entry.final != nil || entry.engine == nil || entry.turnStarted.IsZero() {
			entry.mu.Unlock()
			continue
		}
		before := entry.engine.Snapshot()
		if before.Phase == uno.BlockingSwap {
			// The target has a short, dedicated window; expiry allows the swap.
			if before.Pending != nil && before.Pending.SwapTarget != 0 && now.Sub(entry.turnStarted) >= timeout {
				results = append(results, ExpiredTurn{GameID: before.ID, ChatID: entry.chatID, PlayerID: before.Pending.SwapTarget, Revision: before.Revision, Block: true})
			}
			entry.mu.Unlock()
			continue
		}
		if before.Phase != uno.TakingTurn || before.CurrentPlayerID == 0 {
			entry.mu.Unlock()
			continue
		}
		effective := m.policy.effectiveTimeout(timeout, entry.skipCount[before.CurrentPlayerID])
		if now.Sub(entry.turnStarted) < effective {
			entry.mu.Unlock()
			continue
		}
		results = append(results, ExpiredTurn{GameID: before.ID, ChatID: entry.chatID, PlayerID: before.CurrentPlayerID, Revision: before.Revision})
		entry.mu.Unlock()
	}
	return results
}

func (m *manager) skipTurn(ctx context.Context, candidate ExpiredTurn, timeout time.Duration, now time.Time) (Outcome, bool) {
	entry, err := m.lockGame(ctx, candidate.GameID)
	if err != nil {
		return Outcome{}, false
	}
	defer entry.mu.Unlock()
	if entry.final != nil || entry.engine == nil || entry.chatID != candidate.ChatID || entry.turnStarted.IsZero() {
		return Outcome{}, false
	}
	before := entry.engine.Snapshot()
	if candidate.Block {
		if before.Phase != uno.BlockingSwap || before.Pending == nil || before.Pending.SwapTarget != candidate.PlayerID || before.Revision != candidate.Revision || ctx.Err() != nil {
			return Outcome{}, false
		}
		if now.Sub(entry.turnStarted) < timeout {
			return Outcome{}, false
		}
		result, err := entry.engine.Apply(uno.Action{Type: uno.AllowSwap, PlayerID: candidate.PlayerID, Revision: candidate.Revision})
		if err != nil {
			return Outcome{}, false
		}
		return m.publish(entry, before, entry.engine.Snapshot(), result), true
	}
	if before.Phase != uno.TakingTurn || before.CurrentPlayerID == 0 || before.CurrentPlayerID != candidate.PlayerID || before.Revision != candidate.Revision || ctx.Err() != nil {
		return Outcome{}, false
	}
	effective := m.policy.effectiveTimeout(timeout, entry.skipCount[candidate.PlayerID])
	if now.Sub(entry.turnStarted) < effective {
		return Outcome{}, false
	}
	result, err := entry.engine.Apply(uno.Action{Type: uno.PenaltySkip, PlayerID: candidate.PlayerID, Revision: candidate.Revision})
	if err != nil {
		return Outcome{}, false
	}
	m.recordSkip(entry, candidate.PlayerID)
	outcome := m.publish(entry, before, entry.engine.Snapshot(), result)
	outcome.Skip = &SkipNotice{PlayerID: candidate.PlayerID, Remaining: m.policy.effectiveTimeout(timeout, entry.skipCount[candidate.PlayerID])}
	return outcome, true
}

// migrateChat moves the active game (and retained summaries) from oldChat to
// newChat. Lock ordering matches resetChat: entry lock first, index lock
// second, so it cannot deadlock against Apply.
func (m *manager) migrateChat(ctx context.Context, oldChat, newChat ChatID) bool {
	for {
		if ctx.Err() != nil {
			return false
		}
		m.indexMu.RLock()
		activeID, hasActive := m.byChat[oldChat]
		record := m.byID[activeID]
		_, newOccupied := m.byChat[newChat]
		m.indexMu.RUnlock()
		if newOccupied {
			return false
		}
		if !hasActive || record.entry == nil {
			// Only retained summaries to rekey, if any.
			m.indexMu.Lock()
			if _, occupied := m.byChat[newChat]; occupied {
				m.indexMu.Unlock()
				return false
			}
			if currentID, stillActive := m.byChat[oldChat]; stillActive && currentID != activeID {
				m.indexMu.Unlock()
				continue
			}
			moved := m.rekeySummariesLocked(oldChat, newChat)
			m.indexMu.Unlock()
			return moved
		}
		entry := record.entry
		if !lockMutexContext(ctx, &entry.mu) {
			return false
		}
		m.indexMu.Lock()
		currentID, stillActive := m.byChat[oldChat]
		if !stillActive || currentID != activeID {
			m.indexMu.Unlock()
			entry.mu.Unlock()
			continue
		}
		if _, occupied := m.byChat[newChat]; occupied {
			m.indexMu.Unlock()
			entry.mu.Unlock()
			return false
		}
		delete(m.byChat, oldChat)
		m.byChat[newChat] = activeID
		entry.chatID = newChat
		m.rekeySummariesLocked(oldChat, newChat)
		m.indexMu.Unlock()
		entry.mu.Unlock()
		return true
	}
}

// rekeySummariesLocked rewrites the chat id on retained summaries. indexMu
// must be held for writing. It reports whether anything moved.
func (m *manager) rekeySummariesLocked(oldChat, newChat ChatID) bool {
	moved := false
	for id, record := range m.byID {
		if record.summary.ChatID != oldChat {
			continue
		}
		record.summary.ChatID = newChat
		m.byID[id] = record
		moved = true
	}
	return moved
}
