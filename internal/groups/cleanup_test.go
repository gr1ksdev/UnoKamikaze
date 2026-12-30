package groups

import (
	"context"
	"testing"
)

// cleanupRepo is a countingRepo that also records cleanup calls, standing
// in for the durable store behind the cache.
type cleanupRepo struct {
	countingRepo
	deleted  []int64
	migrated [][2]int64
}

func (r *cleanupRepo) DeleteGroupData(_ context.Context, chatID int64) (GroupDataCounts, error) {
	r.deleted = append(r.deleted, chatID)
	return GroupDataCounts{Configs: 1, GroupStats: 2}, nil
}

func (r *cleanupRepo) MigrateGroupData(_ context.Context, oldChatID, newChatID int64) (GroupDataCounts, error) {
	r.migrated = append(r.migrated, [2]int64{oldChatID, newChatID})
	return GroupDataCounts{Configs: 1}, nil
}

func (r *cleanupRepo) ClearGroupRemoval(context.Context, int64) {}

func TestCachedRepositoryRemovalTombstone(t *testing.T) {
	repo := &cleanupRepo{countingRepo: countingRepo{config: Defaults(42)}}
	cache := NewCachedRepository(repo)
	ctx := t.Context()

	if _, err := cache.GetOrCreateGroupConfig(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if err := cache.ObserveGroupTitle(ctx, 42, "Grupo UNO"); err != nil {
		t.Fatal(err)
	}
	gets, writes := repo.gets, repo.titleWrite

	counts, err := cache.DeleteGroupData(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Configs != 1 || len(repo.deleted) != 1 || repo.deleted[0] != 42 {
		t.Fatalf("deletion not delegated: counts=%+v deleted=%v", counts, repo.deleted)
	}

	// A late command or title observation for the removed group must not
	// recreate anything: reads serve defaults, writes are no-ops, and the
	// wrapped repository is never touched.
	cfg, err := cache.GetOrCreateGroupConfig(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if cfg != Defaults(42) {
		t.Fatalf("removed group read = %+v, want defaults", cfg)
	}
	if err := cache.ObserveGroupTitle(ctx, 42, "Grupo UNO"); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.SetRankingSystem(ctx, 42, Legacy); err != nil {
		t.Fatal(err)
	}
	if repo.gets != gets || repo.titleWrite != writes {
		t.Fatalf("tombstoned group touched repository: gets %d->%d writes %d->%d",
			gets, repo.gets, writes, repo.titleWrite)
	}

	// Deleting again is idempotent at this layer too.
	if _, err := cache.DeleteGroupData(ctx, 42); err != nil {
		t.Fatal(err)
	}

	// Rejoining lifts the tombstone and the group is observed again.
	cache.ClearGroupRemoval(ctx, 42)
	if _, err := cache.GetOrCreateGroupConfig(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if repo.gets != gets+1 {
		t.Fatalf("rejoined group did not reach repository: gets=%d want %d", repo.gets, gets+1)
	}
}

func TestCachedRepositoryMigrationRekeysAndTombstonesOld(t *testing.T) {
	repo := &cleanupRepo{countingRepo: countingRepo{config: Defaults(-100)}}
	cache := NewCachedRepository(repo)
	ctx := t.Context()

	if _, err := cache.GetOrCreateGroupConfig(ctx, -100); err != nil {
		t.Fatal(err)
	}
	if err := cache.ObserveGroupTitle(ctx, -100, "Grupo UNO"); err != nil {
		t.Fatal(err)
	}
	gets := repo.gets

	if _, err := cache.MigrateGroupData(ctx, -100, -200); err != nil {
		t.Fatal(err)
	}
	if len(repo.migrated) != 1 || repo.migrated[0] != [2]int64{-100, -200} {
		t.Fatalf("migration not delegated: %v", repo.migrated)
	}

	// The config now answers under the new id from cache, rekeyed.
	cfg, err := cache.GetOrCreateGroupConfig(ctx, -200)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ChatID != -200 {
		t.Fatalf("migrated config chat = %d, want -200", cfg.ChatID)
	}
	if repo.gets != gets {
		t.Fatalf("migrated config was not served from cache: gets %d->%d", gets, repo.gets)
	}
	// The old id is dead: late writes addressed to it recreate nothing.
	if err := cache.ObserveGroupTitle(ctx, -100, "Grupo UNO"); err != nil {
		t.Fatal(err)
	}
	if repo.titleWrite != 1 {
		t.Fatalf("old chat id recreated title: writes=%d", repo.titleWrite)
	}
}

func TestServiceCleanupRequiresCleanupRepository(t *testing.T) {
	svc := Service{Repository: &countingRepo{config: Defaults(1)}}
	if _, err := svc.DeleteGroupData(t.Context(), 1); err == nil {
		t.Fatal("expected error when repository cannot clean up")
	}
	if _, err := svc.MigrateGroupData(t.Context(), 1, 2); err == nil {
		t.Fatal("expected error when repository cannot migrate")
	}
	// ClearGroupRemoval stays silent instead of failing the join path.
	svc.ClearGroupRemoval(t.Context(), 1)
}
