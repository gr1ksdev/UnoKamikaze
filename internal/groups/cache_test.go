package groups

import (
	"context"
	"testing"
	"time"
)

type countingRepo struct {
	config     Config
	global     bool
	gets       int
	titleWrite int
	globalGets int
}

func (r *countingRepo) GetOrCreateGroupConfig(_ context.Context, chatID int64) (Config, error) {
	r.gets++
	c := r.config
	c.ChatID = chatID
	return c, nil
}
func (r *countingRepo) SetRankingSystem(_ context.Context, _ int64, s RankingSystem) (Config, error) {
	r.config.RankingSystem = s
	return r.config, nil
}
func (r *countingRepo) SetSwapHands(_ context.Context, _ int64, s SwapHandsSetting) (Config, error) {
	r.config.SwapHands = s
	return r.config, nil
}
func (r *countingRepo) SetInstalledBy(_ context.Context, _ int64, id int64) (Config, error) {
	r.config.InstalledByUserID = &id
	return r.config, nil
}
func (r *countingRepo) ObserveGroupTitle(_ context.Context, _ int64, title string) error {
	r.titleWrite++
	r.config.Title = title
	return nil
}
func (r *countingRepo) GetGlobalSwapHands(context.Context) (bool, error) {
	r.globalGets++
	return r.global, nil
}
func (r *countingRepo) SetGlobalSwapHands(_ context.Context, enabled bool) (bool, error) {
	r.global = enabled
	return enabled, nil
}

func TestCachedRepositoryTitleOnlyWritesOnChange(t *testing.T) {
	repo := &countingRepo{config: Defaults(42)}
	cache := NewCachedRepository(repo)
	ctx := t.Context()

	for range 3 {
		if err := cache.ObserveGroupTitle(ctx, 42, "Grupo UNO"); err != nil {
			t.Fatal(err)
		}
	}
	if repo.titleWrite != 1 {
		t.Fatalf("same title wrote %d times, want 1", repo.titleWrite)
	}
	if err := cache.ObserveGroupTitle(ctx, 42, "  Grupo UNO  "); err != nil {
		t.Fatal(err)
	}
	if repo.titleWrite != 1 {
		t.Fatalf("whitespace-only change wrote, writes=%d", repo.titleWrite)
	}
	if err := cache.ObserveGroupTitle(ctx, 42, "Grupo Novo"); err != nil {
		t.Fatal(err)
	}
	if repo.titleWrite != 2 {
		t.Fatalf("changed title writes=%d, want 2", repo.titleWrite)
	}
	// Another group is tracked independently.
	if err := cache.ObserveGroupTitle(ctx, 43, "Grupo Novo"); err != nil {
		t.Fatal(err)
	}
	if repo.titleWrite != 3 {
		t.Fatalf("other group writes=%d, want 3", repo.titleWrite)
	}
}

func TestCachedRepositoryConfigTTLAndWriteThrough(t *testing.T) {
	repo := &countingRepo{config: Defaults(42)}
	now := time.Now()
	cache := newCachedRepository(repo, time.Minute, func() time.Time { return now })
	ctx := t.Context()

	for range 3 {
		if _, err := cache.GetOrCreateGroupConfig(ctx, 42); err != nil {
			t.Fatal(err)
		}
	}
	if repo.gets != 1 {
		t.Fatalf("config fetched %d times within TTL, want 1", repo.gets)
	}

	// A write through the cache is visible immediately, no stale read.
	if _, err := cache.SetSwapHands(ctx, 42, SwapOff); err != nil {
		t.Fatal(err)
	}
	got, err := cache.GetOrCreateGroupConfig(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if got.SwapHands != SwapOff {
		t.Fatalf("after SetSwapHands cache served %q, want off", got.SwapHands)
	}
	if repo.gets != 1 {
		t.Fatalf("write-through still refetched, gets=%d", repo.gets)
	}

	// After the TTL the next read goes back to the repository.
	now = now.Add(2 * time.Minute)
	if _, err := cache.GetOrCreateGroupConfig(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if repo.gets != 2 {
		t.Fatalf("config fetched %d times after TTL, want 2", repo.gets)
	}
}

func TestCachedRepositoryGlobalTTLAndWriteThrough(t *testing.T) {
	repo := &countingRepo{config: Defaults(42), global: true}
	now := time.Now()
	cache := newCachedRepository(repo, time.Minute, func() time.Time { return now })
	ctx := t.Context()

	for range 3 {
		enabled, err := cache.GetGlobalSwapHands(ctx)
		if err != nil || !enabled {
			t.Fatalf("global = %v, %v; want true, nil", enabled, err)
		}
	}
	if repo.globalGets != 1 {
		t.Fatalf("global fetched %d times within TTL, want 1", repo.globalGets)
	}

	if _, err := cache.SetGlobalSwapHands(ctx, false); err != nil {
		t.Fatal(err)
	}
	enabled, err := cache.GetGlobalSwapHands(ctx)
	if err != nil || enabled {
		t.Fatalf("after SetGlobalSwapHands cache served %v, %v; want false, nil", enabled, err)
	}
	if repo.globalGets != 1 {
		t.Fatalf("write-through still refetched, gets=%d", repo.globalGets)
	}

	now = now.Add(2 * time.Minute)
	if _, err := cache.GetGlobalSwapHands(ctx); err != nil {
		t.Fatal(err)
	}
	if repo.globalGets != 2 {
		t.Fatalf("global fetched %d times after TTL, want 2", repo.globalGets)
	}
}

// The per-group maps are capped: inserting beyond the cap evicts (expired
// first for configs) instead of growing forever, and an evicted group just
// costs one more repository round trip — semantics do not change.
func TestCachedRepositoryMapsAreCapped(t *testing.T) {
	repo := &countingRepo{config: Defaults(42)}
	cache := NewCachedRepository(repo)
	cache.maxEntries = 8
	ctx := t.Context()

	for chatID := int64(1); chatID <= 64; chatID++ {
		if _, err := cache.GetOrCreateGroupConfig(ctx, chatID); err != nil {
			t.Fatal(err)
		}
		if err := cache.ObserveGroupTitle(ctx, chatID, "Grupo"); err != nil {
			t.Fatal(err)
		}
		if len(cache.configs) > cache.maxEntries {
			t.Fatalf("configs grew to %d, cap is %d", len(cache.configs), cache.maxEntries)
		}
		if len(cache.titles) > cache.maxEntries {
			t.Fatalf("titles grew to %d, cap is %d", len(cache.titles), cache.maxEntries)
		}
	}

	// The most recent group is still cached: no extra fetch or title write.
	gets, writes := repo.gets, repo.titleWrite
	if _, err := cache.GetOrCreateGroupConfig(ctx, 64); err != nil {
		t.Fatal(err)
	}
	if err := cache.ObserveGroupTitle(ctx, 64, "Grupo"); err != nil {
		t.Fatal(err)
	}
	if repo.gets != gets || repo.titleWrite != writes {
		t.Fatalf("recent group was evicted: gets %d->%d, title writes %d->%d", gets, repo.gets, writes, repo.titleWrite)
	}

	// An evicted group still resolves correctly through the repository.
	if _, err := cache.GetOrCreateGroupConfig(ctx, 1); err != nil {
		t.Fatal(err)
	}
}
