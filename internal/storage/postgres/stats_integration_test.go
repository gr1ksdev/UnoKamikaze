//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
)

func TestReadPlayerStatsCountsAppliedRankingImports(t *testing.T) {
	s := prepareRanking(t, groups.Legacy)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)

	for _, u := range []groups.KnownUser{
		{ChatID: 42, UserID: 101, DisplayName: "Volin", LastSeenAt: now},
		{ChatID: 42, UserID: 102, DisplayName: "rafa", LastSeenAt: now},
		{ChatID: 42, UserID: 104, DisplayName: "zero", LastSeenAt: now},
	} {
		if err := s.ObserveGroupUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	imp, err := rankingimport.Parse(42, 101, "Volin - 10\nrafa - 1\nzero - 0", now)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := s.StageImport(ctx, imp)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.ApplyImport(ctx, rankingimport.ApplyRequest{ChatID: 42, ImportID: staged.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.NewlyApplied) != 3 {
		t.Fatalf("expected all import entries applied, got %+v", res)
	}

	volin, err := s.ReadPlayerStats(ctx, 42, 101, now)
	if err != nil {
		t.Fatal(err)
	}
	if volin.System != groups.Legacy || volin.Games != 10 || volin.Wins != 10 || volin.Score != 1000 {
		t.Fatalf("unexpected imported-only stats: %+v", volin)
	}
	if volin.BestPosition != 0 || volin.AvgPosition != "" {
		t.Fatalf("imported-only stats invented placements: %+v", volin)
	}

	rafa, err := s.ReadPlayerStats(ctx, 42, 102, now)
	if err != nil {
		t.Fatal(err)
	}
	if rafa.System != groups.Legacy || rafa.Games != 1 || rafa.Wins != 1 || rafa.Score != 100 {
		t.Fatalf("unexpected imported-only stats: %+v", rafa)
	}

	zero, err := s.ReadPlayerStats(ctx, 42, 104, now)
	if err != nil {
		t.Fatal(err)
	}
	if zero.System != groups.Legacy || zero.Games != 1 || zero.Wins != 0 || zero.Score != 0 {
		t.Fatalf("unexpected zero-win imported stats: %+v", zero)
	}
	if !zero.HasHistory() {
		t.Fatalf("zero-win import must still count as a scored game: %+v", zero)
	}

	unknown, err := s.ReadPlayerStats(ctx, 42, 103, now)
	if err != nil {
		t.Fatal(err)
	}
	if unknown.HasHistory() {
		t.Fatalf("unknown player gained history: %+v", unknown)
	}

	// A real Legacy match must add to the imported history without replacing it.
	game := eligibleResult(t, groups.Legacy, 2, 0, "completed")
	game.GameID = "after-import"
	game.FinishedAt = now.Add(time.Second)
	game.Players[0].UserID = 101
	game.Players[0].DisplayName = "Volin"
	game.Players[1].UserID = 102
	game.Players[1].DisplayName = "rafa"
	if _, err := s.RecordCompletedGame(ctx, game); err != nil {
		t.Fatal(err)
	}

	volin, err = s.ReadPlayerStats(ctx, 42, 101, now)
	if err != nil {
		t.Fatal(err)
	}
	if volin.Games != 11 || volin.Wins != 11 || volin.Score != 1100 || volin.BestPosition != 1 || volin.AvgPosition != "1.00" {
		t.Fatalf("unexpected imported+real stats: %+v", volin)
	}

	rafa, err = s.ReadPlayerStats(ctx, 42, 102, now)
	if err != nil {
		t.Fatal(err)
	}
	if rafa.Games != 2 || rafa.Wins != 1 || rafa.Score != 100 || rafa.BestPosition != 2 || rafa.AvgPosition != "2.00" {
		t.Fatalf("unexpected imported+real stats: %+v", rafa)
	}

	global, err := s.ReadPlayerStats(ctx, 0, 101, now)
	if err != nil {
		t.Fatal(err)
	}
	if global.Games != 11 || global.Wins != 11 || global.Score != 1100 {
		t.Fatalf("unexpected global stats: %+v", global)
	}
}
