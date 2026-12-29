package postgres

import (
	"context"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
)

var _ ranking.MonthlyPlayerStatsRepository = (*Store)(nil)

// ReadMonthlyPlayerStats reads the player's scored games of the current
// ranking month in one system, oldest first, and folds them into the card
// numbers. A zero chatID aggregates every group playing that system.
// Legacy ranking imports carry no per-game position or date, so they cannot
// feed streaks or average position and stay out of the monthly card.
func (s *Store) ReadMonthlyPlayerStats(ctx context.Context, chatID, userID int64, system groups.RankingSystem, at time.Time) (ranking.MonthlyPlayerStats, error) {
	if userID <= 0 {
		return ranking.MonthlyPlayerStats{}, groups.ErrInvalid
	}
	if at.IsZero() {
		at = time.Now()
	}
	monthStart := ranking.MonthStart(at)
	const query = `
SELECT p.position, g.participant_count, coalesce(p.score_units, 0)
FROM completed_game_players p JOIN completed_games g USING(game_id)
WHERE p.user_id=$2 AND g.scoring_status='scored' AND g.ranking_system=$3
 AND ($1::bigint = 0 OR g.chat_id=$1)
 AND g.finished_at >= $4 AND g.finished_at < $5
 AND ((p.final_status='went_out' AND p.went_out) OR (p.final_status='playing' AND NOT p.went_out))
ORDER BY g.finished_at, g.game_id`
	rows, err := s.pool.Query(ctx, query, chatID, userID, string(system), monthStart, monthStart.AddDate(0, 1, 0))
	if err != nil {
		return ranking.MonthlyPlayerStats{}, operationError(ctx, "read monthly player stats")
	}
	defer rows.Close()

	var games []ranking.MonthlyGameRow
	for rows.Next() {
		var row ranking.MonthlyGameRow
		var score int64
		if err := rows.Scan(&row.Position, &row.Participants, &score); err != nil {
			return ranking.MonthlyPlayerStats{}, operationError(ctx, "scan monthly player stats")
		}
		row.Score = ranking.Units(score)
		games = append(games, row)
	}
	if err := rows.Err(); err != nil {
		return ranking.MonthlyPlayerStats{}, operationError(ctx, "read monthly player stats")
	}
	return ranking.ComputeMonthlyStats(system, games), nil
}
