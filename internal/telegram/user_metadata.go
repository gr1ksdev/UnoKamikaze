package telegram

import (
	"strings"
	"sync"

	"github.com/mymmrac/telego"
)

func observedName(user telego.User) string {
	return strings.TrimSpace(user.FirstName + " " + user.LastName)
}

type observedUserKey struct {
	chatID int64
	userID int64
}

// observedUserCache deduplicates writes to known_group_users so passive
// message observation only hits PostgreSQL when a user is new or changed name.
type observedUserCache struct {
	mu      sync.Mutex
	entries map[observedUserKey]string
	order   []observedUserKey
	limit   int
}

func newObservedUserCache(limit int) *observedUserCache {
	if limit <= 0 {
		limit = 20000
	}
	return &observedUserCache{
		entries: make(map[observedUserKey]string),
		limit:   limit,
	}
}

func observedSignature(displayName, username string) string {
	return displayName + "\x00" + username
}

func (c *observedUserCache) IsCurrent(chatID, userID int64, displayName, username string) bool {
	if c == nil {
		return false
	}
	key := observedUserKey{chatID: chatID, userID: userID}
	sig := observedSignature(displayName, username)
	c.mu.Lock()
	defer c.mu.Unlock()
	prev, ok := c.entries[key]
	return ok && prev == sig
}

func (c *observedUserCache) Mark(chatID, userID int64, displayName, username string) {
	if c == nil {
		return
	}
	key := observedUserKey{chatID: chatID, userID: userID}
	sig := observedSignature(displayName, username)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		if len(c.entries) >= c.limit && len(c.order) > 0 {
			evict := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, evict)
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = sig
}
