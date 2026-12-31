//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

// The monthly card reads only real scored games of the current month:
// positions feed wins, last places, streaks and average position.
func TestReadMonthlyPlayerStats(t *testing.T) {
	s := prepareRanking(t, groups.Updated)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)

	record := func(id string, finished time.Time, order ...int64) {
		t.Helper()
		game := eligibleResult(t, groups.Updated, len(order), 0, "completed")
		game.GameID = id
		game.StartedAt = finished.Add(-time.Minute)
		game.FinishedAt = finished
		for i, userID := range order {
			game.Players[i].UserID = userID
		}
		if _, err := s.RecordCompletedGame(ctx, game); err != nil {
			t.Fatal(err)
		}
	}
	// Volin (101): 1st of 4, last of 2, 2nd of 3 — streak 1, best 1.
	record("m1", now.Add(-3*time.Hour), 101, 102, 103, 104)
	record("m2", now.Add(-2*time.Hour), 102, 101)
	record("m3", now.Add(-time.Hour), 102, 101, 103)
	// Last month must not count.
	record("old", ranking.MonthStart(now).Add(-time.Hour), 101, 102)

	stats, err := s.ReadMonthlyPlayerStats(ctx, 42, 101, groups.Updated, now)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Games != 3 || stats.Wins != 1 || stats.LastPlaces != 1 ||
		stats.CurrentStreak != 1 || stats.BestStreak != 1 || stats.PositionSum != 5 {
		t.Fatalf("unexpected monthly stats: %+v", stats)
	}
	if stats.Score != 500+0+250 {
		t.Fatalf("unexpected monthly score: %+v", stats)
	}

	// Zero chat aggregates across groups of the system; other system is empty.
	global, err := s.ReadMonthlyPlayerStats(ctx, 0, 101, groups.Updated, now)
	if err != nil || global != stats {
		t.Fatalf("global monthly stats: %+v err=%v", global, err)
	}
	legacy, err := s.ReadMonthlyPlayerStats(ctx, 42, 101, groups.Legacy, now)
	if err != nil || legacy.Games != 0 {
		t.Fatalf("legacy monthly stats: %+v err=%v", legacy, err)
	}
	unknown, err := s.ReadMonthlyPlayerStats(ctx, 42, 999, groups.Updated, now)
	if err != nil || unknown.Games != 0 {
		t.Fatalf("unknown player stats: %+v err=%v", unknown, err)
	}
}
