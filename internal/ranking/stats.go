package ranking

import (
	"context"
	"fmt"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
)

// MonthlyPlayerStats summarises one player's scored games in the current
// ranking month, in one ranking system. It feeds the statistics card folded
// under /ranking. A streak is consecutive games without finishing last, in
// both systems: in Vitória that is exactly what scores, and in Colocação it
// is the same plain-language run, so the two cards stay comparable.
type MonthlyPlayerStats struct {
	System        groups.RankingSystem
	Games         int64
	Wins          int64
	LastPlaces    int64
	CurrentStreak int64
	BestStreak    int64
	Score         Units
	// PositionSum backs the average position; kept raw so the caller
	// formats it in the user's language.
	PositionSum int64
}

// MonthlyGameRow is one scored game of the player, oldest first.
type MonthlyGameRow struct {
	Position     int
	Participants int
	Score        Units
}

// ComputeMonthlyStats folds chronological game rows into the card numbers.
// Everything derives from what completed_games/completed_game_players have
// always stored (position, participant count, score), so the whole history
// counts; legacy ranking imports have no per-game rows and stay out.
func ComputeMonthlyStats(system groups.RankingSystem, rows []MonthlyGameRow) MonthlyPlayerStats {
	stats := MonthlyPlayerStats{System: system}
	var streak int64
	for _, row := range rows {
		stats.Games++
		stats.Score += row.Score
		stats.PositionSum += int64(row.Position)
		if row.Position == 1 {
			stats.Wins++
		}
		if row.Participants > 0 && row.Position >= row.Participants {
			stats.LastPlaces++
			streak = 0
			continue
		}
		streak++
		if streak > stats.BestStreak {
			stats.BestStreak = streak
		}
	}
	stats.CurrentStreak = streak
	return stats
}

// MonthlyPlayerStatsRepository reads the current-month games of one player.
// A zero chatID aggregates every group playing the given system.
type MonthlyPlayerStatsRepository interface {
	ReadMonthlyPlayerStats(ctx context.Context, chatID, userID int64, system groups.RankingSystem, at time.Time) (MonthlyPlayerStats, error)
}

// ReadMonthlyPlayerStats returns the player's current-month statistics in a
// group, or across every group of the system when chatID is zero.
func (s *Service) ReadMonthlyPlayerStats(ctx context.Context, chatID, userID int64, system groups.RankingSystem) (MonthlyPlayerStats, error) {
	if s == nil || s.Repository == nil {
		return MonthlyPlayerStats{}, fmt.Errorf("ranking: reading is not configured")
	}
	if userID <= 0 {
		return MonthlyPlayerStats{}, fmt.Errorf("ranking: invalid user")
	}
	return s.Repository.ReadMonthlyPlayerStats(ctx, chatID, userID, system, s.now())
}
