package game

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/uno"
)

// TEMPORARY DIAGNOSTIC (2026-12-29): Gabriel reports that whoever starts /
// opens a game almost always is dealt a wild card (9 of 10 games). Code
// audits and simulations found no defect, so this logs every real initial
// deal to measure it in production. Only wild / +4 counts per player are
// logged, never the full hand. Remove this file and its call in
// Service.Apply once enough real games have been collected.
//
// One line per game, e.g.:
//
//	msg="diagnostic: initial deal wild counts" chat_id=-100123 game_id=abc
//	kind=group players_count=4 dealer_id=111 starter_id=222 opener_id=333
//	players="1:111:wild=1,draw_four=0;2:222:wild=0,draw_four=1;..."
//
// players entries are "position:player_id:wild=N,draw_four=N" in join
// order (position 1 is the first to join, normally the dealer).
// starter_id is who pressed start; opener_id is who takes the first turn.
func logInitialDealDiagnostic(ctx context.Context, entry *managedGame, starterID uno.PlayerID, state uno.State) {
	rankByID := make(map[uno.CardID]uno.Rank, len(state.Cards))
	for _, c := range state.Cards {
		rankByID[c.ID] = c.Rank
	}
	entries := make([]string, 0, len(state.Order))
	for i, id := range state.Order {
		wild, drawFour := 0, 0
		if p := state.Player(id); p != nil {
			for _, cardID := range p.Hand {
				switch rankByID[cardID] {
				case uno.Wild:
					wild++
				case uno.WildDrawFour:
					drawFour++
				}
			}
		}
		entries = append(entries, fmt.Sprintf("%d:%d:wild=%d,draw_four=%d", i+1, id, wild, drawFour))
	}
	slog.Default().InfoContext(ctx, "diagnostic: initial deal wild counts",
		"chat_id", int64(entry.chatID),
		"game_id", string(state.ID),
		"kind", string(entry.kind),
		"players_count", len(state.Order),
		"dealer_id", int64(state.DealerID),
		"starter_id", int64(starterID),
		"opener_id", int64(state.CurrentPlayerID),
		"players", strings.Join(entries, ";"),
	)
}
