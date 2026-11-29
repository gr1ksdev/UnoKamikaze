package game

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

func duelState(reason uno.FinishReason) uno.State {
	return uno.State{
		ID:           "duel-1",
		Revision:     9,
		Phase:        uno.Finished,
		FinishReason: reason,
		Players:      []uno.Player{{ID: 1, Status: uno.WentOut}, {ID: 2, Status: uno.Playing}},
		Placements:   []uno.Placement{{PlayerID: 1, Position: 1, WentOut: true}, {PlayerID: 2, Position: 2}},
	}
}

func TestFinalResultMarksDuelAndValidates(t *testing.T) {
	entry := &managedGame{kind: KindX1, chatID: -100, startedAt: time.Now().UTC(), groupConfig: groups.Defaults(-100).Snapshot()}
	result := finalResult(entry, duelState(uno.FinishedNormally))
	if result == nil {
		t.Fatal("completed duel produced no result")
	}
	if result.RoomType != ranking.RoomDuel || result.Origin != "x1" {
		t.Fatalf("wrong duel scope: room=%q origin=%q", result.RoomType, result.Origin)
	}
	prepared, err := ranking.Prepare(*result)
	if err != nil {
		t.Fatalf("duel result did not validate: %v", err)
	}
	if prepared.EligibleCount() != 2 {
		t.Fatalf("eligible = %d, want 2", prepared.EligibleCount())
	}
}

func TestFinalResultSkipsInterruptedDuel(t *testing.T) {
	entry := &managedGame{kind: KindX1, chatID: -100, startedAt: time.Now().UTC(), groupConfig: groups.Defaults(-100).Snapshot()}
	if result := finalResult(entry, duelState(uno.FinishedByDeparture)); result != nil {
		t.Fatalf("departure duel should not be recorded: %+v", result)
	}
}

func TestNormalGameKeepsGroupScope(t *testing.T) {
	entry := &managedGame{kind: KindGroup, chatID: -100, startedAt: time.Now().UTC(), groupConfig: groups.Defaults(-100).Snapshot()}
	result := finalResult(entry, duelState(uno.FinishedNormally))
	if result == nil || result.RoomType != ranking.RoomGroup || result.Origin != "inline" {
		t.Fatalf("normal game scope changed: %+v", result)
	}
}
