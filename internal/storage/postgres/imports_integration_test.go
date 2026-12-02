//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
)

func TestRankingImportConversionSumReconcileAndLink(t *testing.T) {
	s := prepareRanking(t, groups.Updated)
	ctx := t.Context()

	// Seed an existing Colocação game in chat 42 and an unrelated x1 duel.
	g := eligibleResult(t, groups.Updated, 2, 0, "completed")
	g.GameID = "updated-before-import"
	if _, err := s.RecordCompletedGame(ctx, g); err != nil {
		t.Fatal(err)
	}

	// Known users in chat 42: Volin and rafa exist; Melinda does not yet.
	now := time.Now().UTC()
	for _, u := range []groups.KnownUser{
		{ChatID: 42, UserID: 101, DisplayName: "Volin", LastSeenAt: now},
		{ChatID: 42, UserID: 102, DisplayName: "rafa", LastSeenAt: now},
	} {
		if err := s.ObserveGroupUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	raw := "Ranking del mes \nVolin - 10\nrafa - 1\n❀ೃ ⩜⃝ Melinda ⩜⃝ೃ❀ೃ - 3"
	imp, err := rankingimport.Parse(42, 101, raw, now)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := s.StageImport(ctx, imp)
	if err != nil {
		t.Fatal(err)
	}
	// Duplicate staging returns the same import idempotently.
	stagedAgain, err := s.StageImport(ctx, imp)
	if err != nil || stagedAgain.ID != staged.ID {
		t.Fatalf("duplicate stage mismatch: %+v, err=%v", stagedAgain, err)
	}

	// Applying without reset confirmation must fail on Updated groups.
	if _, err := s.ApplyImport(ctx, rankingimport.ApplyRequest{ChatID: 42, ImportID: staged.ID, Now: now}); !errors.Is(err, rankingimport.ErrConfirmationRequired) {
		t.Fatalf("expected ErrConfirmationRequired, got %v", err)
	}

	// Confirming conversion wipes old Updated data, switches to Legacy, and applies Volin + rafa.
	res, err := s.ApplyImport(ctx, rankingimport.ApplyRequest{ChatID: 42, ImportID: staged.ID, ResetUpdatedToLegacy: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if !res.GroupConverted || !res.DeletedExistingData || len(res.NewlyApplied) != 2 || len(res.PendingEntries) != 1 {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	if res.Import.Status != rankingimport.ImportStaged {
		t.Fatalf("expected staged while Melinda pending, got %s", res.Import.Status)
	}

	// Re-applying immediately must not double-credit Volin or rafa.
	res2, err := s.ReconcileImport(ctx, 42, staged.ID, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.NewlyApplied) != 0 || res2.AlreadyAppliedCount != 2 || len(res2.PendingEntries) != 1 {
		t.Fatalf("unexpected reconcile before user seen: %+v", res2)
	}

	// Simulate an additional Legacy game played in Go by Volin (+1 pt).
	leg := eligibleResult(t, groups.Legacy, 2, 0, "completed")
	leg.GameID = "legacy-after-import"
	leg.FinishedAt = now.Add(2 * time.Second)
	leg.Players[0].UserID = 101
	leg.Players[0].DisplayName = "Volin"
	leg.Players[1].UserID = 102
	leg.Players[1].DisplayName = "rafa"
	if _, err := s.RecordCompletedGame(ctx, leg); err != nil {
		t.Fatal(err)
	}

	// Now link Melinda manually via LinkEntry (e.g. reply /importranking link 3).
	res3, err := s.LinkEntry(ctx, 42, staged.ID, 3, groups.KnownUser{
		ChatID:      42,
		UserID:      103,
		DisplayName: "Melinda Nova",
		LastSeenAt:  now.Add(3 * time.Second),
	}, now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(res3.NewlyApplied) != 1 || len(res3.PendingEntries) != 0 || res3.Import.Status != rankingimport.ImportApplied {
		t.Fatalf("unexpected link result: %+v", res3)
	}

	// Verify /ranking sums imported + newly played Legacy scores accurately.
	rankSvc := &ranking.Service{Repository: s, Now: func() time.Time { return now }}
	groupRank, err := rankSvc.ListGroupRanking(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if groupRank.System != groups.Legacy || groupRank.Total != 3 {
		t.Fatalf("unexpected group ranking header: %+v", groupRank)
	}
	// Volin: 10 imported + 1 played = 11 pts (1100); Melinda: 3 pts (300); rafa: 1 pt (100)
	if groupRank.Entries[0].UserID != 101 || groupRank.Entries[0].Score != 1100 {
		t.Fatalf("expected Volin 1100, got %+v", groupRank.Entries[0])
	}
	if groupRank.Entries[1].UserID != 103 || groupRank.Entries[1].Score != 300 {
		t.Fatalf("expected Melinda 300, got %+v", groupRank.Entries[1])
	}
	if groupRank.Entries[2].UserID != 102 || groupRank.Entries[2].Score != 100 {
		t.Fatalf("expected rafa 100, got %+v", groupRank.Entries[2])
	}
}
