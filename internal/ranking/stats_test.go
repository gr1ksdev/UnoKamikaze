package ranking

import (
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
)

func TestComputeMonthlyStatsBothSystems(t *testing.T) {
	rows := []MonthlyGameRow{
		{Position: 1, Participants: 4, Score: 1000},
		{Position: 2, Participants: 4, Score: 667},
		{Position: 4, Participants: 4, Score: 0}, // last: streak breaks
		{Position: 3, Participants: 5, Score: 500},
		{Position: 1, Participants: 2, Score: 1000},
		{Position: 2, Participants: 3, Score: 500},
	}
	got := ComputeMonthlyStats(groups.Updated, rows)
	want := MonthlyPlayerStats{
		System: groups.Updated, Games: 6, Wins: 2, LastPlaces: 1,
		CurrentStreak: 3, BestStreak: 3, Score: 3667, PositionSum: 13,
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	empty := ComputeMonthlyStats(groups.Legacy, nil)
	if empty.Games != 0 || empty.CurrentStreak != 0 || empty.BestStreak != 0 {
		t.Fatalf("empty stats: %+v", empty)
	}
	// A two-player loss is last place; the streak resets to zero.
	loss := ComputeMonthlyStats(groups.Legacy, []MonthlyGameRow{
		{Position: 1, Participants: 2, Score: 100},
		{Position: 2, Participants: 2, Score: 0},
	})
	if loss.LastPlaces != 1 || loss.CurrentStreak != 0 || loss.BestStreak != 1 {
		t.Fatalf("duel loss stats: %+v", loss)
	}
}
