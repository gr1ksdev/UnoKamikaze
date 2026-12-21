package groups

import (
	"context"
	"strings"
	"sync"
	"time"
)

// DefaultCacheTTL bounds how long a cached group/global config may be served
// without re-reading the database. Writes made through this same wrapper
// update the cache immediately, so the TTL only covers changes made outside
// this process (another instance, a manual SQL edit, a ranking import).
// The bot runs as a single instance today; with several instances sharing
// one database the TTL is the worst-case staleness between them.
const DefaultCacheTTL = 60 * time.Second

// maxCachedGroups bounds each per-group map (configs and titles). Without a
// cap a bot that passes through thousands of groups over months grows these
// maps forever. Eviction is deliberately crude — expired entries first, then
// arbitrary ones down to half the cap — because a miss only costs one extra
// database round trip; no semantics depend on an entry staying cached.
const maxCachedGroups = 4096

type cachedConfig struct {
	config  Config
	expires time.Time
}

type cachedGlobal struct {
	enabled bool
	expires time.Time
	set     bool
}

// CachedRepository wraps a Repository (and its GlobalRepository side, when
// present) with an in-memory cache. The database lives far from the bot, so
// every sequential round trip is user-visible latency on the lobby path:
// group config and the global hand-swap default change rarely, and the group
// title almost never, so none of them should cost a round trip per command.
type CachedRepository struct {
	repo   Repository
	global GlobalRepository
	ttl    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	configs map[int64]cachedConfig
	titles  map[int64]string
	// removed tombstones chats the bot was removed from. A queued command
	// or a late title observation for such a chat must not recreate the
	// group row the cleanup just deleted; reads fall back to defaults and
	// writes become no-ops until the bot rejoins and ClearGroupRemoval
	// lifts the tombstone.
	removed     map[int64]struct{}
	globalCache cachedGlobal
	maxEntries  int
}

var (
	_ Repository        = (*CachedRepository)(nil)
	_ GlobalRepository  = (*CachedRepository)(nil)
	_ CleanupRepository = (*CachedRepository)(nil)
)

// NewCachedRepository wraps repo with DefaultCacheTTL. When repo also
// implements GlobalRepository the global hand-swap default is cached too.
func NewCachedRepository(repo Repository) *CachedRepository {
	return newCachedRepository(repo, DefaultCacheTTL, time.Now)
}

func newCachedRepository(repo Repository, ttl time.Duration, now func() time.Time) *CachedRepository {
	c := &CachedRepository{
		repo:       repo,
		ttl:        ttl,
		now:        now,
		configs:    make(map[int64]cachedConfig),
		titles:     make(map[int64]string),
		removed:    make(map[int64]struct{}),
		maxEntries: maxCachedGroups,
	}
	if global, ok := repo.(GlobalRepository); ok {
		c.global = global
	}
	return c
}

func (c *CachedRepository) isRemoved(chatID int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.removed[chatID]
	return ok
}

func (c *CachedRepository) storeConfig(config Config) {
	c.mu.Lock()
	if _, gone := c.removed[config.ChatID]; gone {
		c.mu.Unlock()
		return
	}
	if _, ok := c.configs[config.ChatID]; !ok && len(c.configs) >= c.maxEntries {
		c.pruneConfigsLocked()
	}
	c.configs[config.ChatID] = cachedConfig{config: config, expires: c.now().Add(c.ttl)}
	c.mu.Unlock()
}

// pruneConfigsLocked frees room in the config map: expired entries go first,
// then arbitrary entries until half the cap remains. Caller holds c.mu.
func (c *CachedRepository) pruneConfigsLocked() {
	now := c.now()
	for id, entry := range c.configs {
		if !now.Before(entry.expires) {
			delete(c.configs, id)
		}
	}
	for id := range c.configs {
		if len(c.configs) <= c.maxEntries/2 {
			break
		}
		delete(c.configs, id)
	}
}

// pruneTitlesLocked frees room in the title map. Titles carry no expiry, so
// eviction is arbitrary down to half the cap; an evicted group simply writes
// its (unchanged) title once more on the next command. Caller holds c.mu.
func (c *CachedRepository) pruneTitlesLocked() {
	for id := range c.titles {
		if len(c.titles) <= c.maxEntries/2 {
			break
		}
		delete(c.titles, id)
	}
}

func (c *CachedRepository) GetOrCreateGroupConfig(ctx context.Context, chatID int64) (Config, error) {
	if c.isRemoved(chatID) {
		return Defaults(chatID), nil
	}
	c.mu.Lock()
	if entry, ok := c.configs[chatID]; ok && c.now().Before(entry.expires) {
		c.mu.Unlock()
		return entry.config, nil
	}
	c.mu.Unlock()

	config, err := c.repo.GetOrCreateGroupConfig(ctx, chatID)
	if err != nil {
		return Config{}, err
	}
	if c.isRemoved(chatID) {
		// Removal landed while the read was in flight; do not resurrect
		// the group in cache (storeConfig also refuses) or in replies.
		return Defaults(chatID), nil
	}
	c.storeConfig(config)
	return config, nil
}

func (c *CachedRepository) SetRankingSystem(ctx context.Context, chatID int64, system RankingSystem) (Config, error) {
	if c.isRemoved(chatID) {
		return Defaults(chatID), nil
	}
	config, err := c.repo.SetRankingSystem(ctx, chatID, system)
	if err != nil {
		return Config{}, err
	}
	c.storeConfig(config)
	return config, nil
}

func (c *CachedRepository) SetSwapHands(ctx context.Context, chatID int64, setting SwapHandsSetting) (Config, error) {
	if c.isRemoved(chatID) {
		return Defaults(chatID), nil
	}
	config, err := c.repo.SetSwapHands(ctx, chatID, setting)
	if err != nil {
		return Config{}, err
	}
	c.storeConfig(config)
	return config, nil
}

func (c *CachedRepository) SetInstalledBy(ctx context.Context, chatID, installerID int64) (Config, error) {
	if c.isRemoved(chatID) {
		return Defaults(chatID), nil
	}
	config, err := c.repo.SetInstalledBy(ctx, chatID, installerID)
	if err != nil {
		return Config{}, err
	}
	c.storeConfig(config)
	return config, nil
}

// ObserveGroupTitle only writes when the title actually changed since this
// process last saw it. The first observation always writes, which also
// creates the group row the same way the uncached upsert did.
func (c *CachedRepository) ObserveGroupTitle(ctx context.Context, chatID int64, title string) error {
	title = strings.TrimSpace(title)
	if chatID == 0 || title == "" || c.isRemoved(chatID) {
		return nil
	}
	c.mu.Lock()
	seen, ok := c.titles[chatID]
	c.mu.Unlock()
	if ok && seen == title {
		return nil
	}
	if err := c.repo.ObserveGroupTitle(ctx, chatID, title); err != nil {
		return err
	}
	c.mu.Lock()
	if _, ok := c.titles[chatID]; !ok && len(c.titles) >= c.maxEntries {
		c.pruneTitlesLocked()
	}
	c.titles[chatID] = title
	c.mu.Unlock()
	return nil
}

func (c *CachedRepository) GetGlobalSwapHands(ctx context.Context) (bool, error) {
	if c.global == nil {
		// No global repository behind the cache: keep the original
		// behaviour, the card stays on.
		return true, nil
	}
	c.mu.Lock()
	if c.globalCache.set && c.now().Before(c.globalCache.expires) {
		enabled := c.globalCache.enabled
		c.mu.Unlock()
		return enabled, nil
	}
	c.mu.Unlock()

	enabled, err := c.global.GetGlobalSwapHands(ctx)
	if err != nil {
		return enabled, err
	}
	c.mu.Lock()
	c.globalCache = cachedGlobal{enabled: enabled, expires: c.now().Add(c.ttl), set: true}
	c.mu.Unlock()
	return enabled, nil
}

func (c *CachedRepository) SetGlobalSwapHands(ctx context.Context, enabled bool) (bool, error) {
	if c.global == nil {
		return enabled, ErrInvalid
	}
	stored, err := c.global.SetGlobalSwapHands(ctx, enabled)
	if err != nil {
		return stored, err
	}
	c.mu.Lock()
	c.globalCache = cachedGlobal{enabled: stored, expires: c.now().Add(c.ttl), set: true}
	c.mu.Unlock()
	return stored, nil
}

// DeleteGroupData delegates the row deletion to the wrapped repository and
// evicts the group's in-memory entries. The tombstone is set even when the
// deletion fails, so late writes cannot recreate rows while the caller
// retries or logs the failure for a later sweep.
func (c *CachedRepository) DeleteGroupData(ctx context.Context, chatID int64) (GroupDataCounts, error) {
	c.mu.Lock()
	delete(c.configs, chatID)
	delete(c.titles, chatID)
	if _, ok := c.removed[chatID]; !ok && len(c.removed) >= c.maxEntries {
		for id := range c.removed {
			if len(c.removed) <= c.maxEntries/2 {
				break
			}
			delete(c.removed, id)
		}
	}
	c.removed[chatID] = struct{}{}
	c.mu.Unlock()

	cleanup, ok := c.repo.(CleanupRepository)
	if !ok {
		return GroupDataCounts{}, ErrInvalid
	}
	return cleanup.DeleteGroupData(ctx, chatID)
}

// MigrateGroupData delegates the row move and rekeys the in-memory entries
// to the new chat id. The old id is tombstoned so a late write addressed to
// it cannot recreate the group under the dead id.
func (c *CachedRepository) MigrateGroupData(ctx context.Context, oldChatID, newChatID int64) (GroupDataCounts, error) {
	cleanup, ok := c.repo.(CleanupRepository)
	if !ok {
		return GroupDataCounts{}, ErrInvalid
	}
	counts, err := cleanup.MigrateGroupData(ctx, oldChatID, newChatID)
	if err != nil {
		return counts, err
	}
	c.mu.Lock()
	if entry, ok := c.configs[oldChatID]; ok {
		entry.config.ChatID = newChatID
		c.configs[newChatID] = entry
		delete(c.configs, oldChatID)
	}
	if title, ok := c.titles[oldChatID]; ok {
		c.titles[newChatID] = title
		delete(c.titles, oldChatID)
	}
	delete(c.removed, newChatID)
	c.removed[oldChatID] = struct{}{}
	c.mu.Unlock()
	return counts, nil
}

// ClearGroupRemoval lifts the tombstone when the bot (re)joins the group.
func (c *CachedRepository) ClearGroupRemoval(_ context.Context, chatID int64) {
	c.mu.Lock()
	delete(c.removed, chatID)
	c.mu.Unlock()
}
