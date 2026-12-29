package telegram

import (
	"github.com/gr1ksdev/UnoKamikaze/internal/game"
	"github.com/gr1ksdev/UnoKamikaze/internal/i18n"
	"log/slog"
	"time"
)

// Handler-level fixtures have a known identity without running Telegram startup.
func newTestBot(api BotAPI, service *game.Service, tokens *TokenStore, renderer *Renderer, ttl time.Duration, logger *slog.Logger) *Bot {
	b := New(api, service, tokens, renderer, ttl, logger)
	b.username = "unokamikaze"
	b.cmdHandler.botUsername = "unokamikaze"
	return b
}

// seedSeenLanguage records a player's last seen Telegram language, as
// if they had just interacted, for system-message tests that build the
// game directly through the service.
func seedSeenLanguage(b *Bot, lang i18n.Lang, ids ...int64) {
	for _, id := range ids {
		b.seenLangs.Store(id, lang)
	}
}
