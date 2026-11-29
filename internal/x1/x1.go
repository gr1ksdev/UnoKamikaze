// Package x1 holds the read model for global head-to-head duel history.
// It has no Telegram, engine or SQL dependency.
package x1

import "context"

// Opponent is one line of a player's global duel history.
type Opponent struct {
	UserID int64
	Name   string
	Wins   int64
	Losses int64
}

// Pair is the total head-to-head record between two players. Names follow the
// sorted user IDs of the pair, so callers display a stable order.
type Pair struct {
	NameA string
	NameB string
	WinsA int64
	WinsB int64
}

type Repository interface {
	ListOpponents(ctx context.Context, userID int64) ([]Opponent, error)
	GetPair(ctx context.Context, userA, userB int64) (Pair, error)
}
