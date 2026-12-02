package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/jackc/pgx/v5"
)

// readImportedPlayerStats returns the games and points credited by applied
// legacy ranking imports. Each 100 units represents one imported win, which
// /stats counts as one scored game.
func (s *Store) readImportedPlayerStats(ctx context.Context, chatID, userID int64) (games, score int64, err error) {
	const query = `
SELECT coalesce(sum(GREATEST(e.source_score_units / 100, 1)), 0)::bigint,
       coalesce(sum(e.source_score_units), 0)::bigint
FROM ranking_import_entries e
JOIN ranking_imports i ON i.import_id = e.import_id
WHERE e.linked_user_id = $2
  AND e.applied_at IS NOT NULL
  AND e.status = 'linked'
  AND ($1::bigint = 0 OR i.chat_id = $1)`
	if err := s.pool.QueryRow(ctx, query, chatID, userID).Scan(&games, &score); err != nil {
		return 0, 0, operationError(ctx, "read imported player stats")
	}
	return games, score, nil
}

var _ ranking.PlayerStatsRepository = (*Store)(nil)

// ReadPlayerStats aggregates the scored, eligible participation of one player,
// including applied legacy ranking imports. A zero chatID aggregates every group.
func (s *Store) ReadPlayerStats(ctx context.Context, chatID, userID int64, at time.Time) (ranking.PlayerStats, error) {
	if userID <= 0 {
		return ranking.PlayerStats{}, groups.ErrInvalid
	}
	if at.IsZero() {
		at = time.Now()
	}
	const query = `
SELECT g.ranking_system,
       count(*)                                    AS games,
       count(*) FILTER (WHERE p.position = 1)      AS wins,
       coalesce(min(p.position), 0)                AS best_position,
       coalesce(round(avg(p.position)::numeric, 2), 0) AS avg_position,
       coalesce(sum(p.score_units), 0)             AS score_units
FROM completed_game_players p JOIN completed_games g USING(game_id)
WHERE p.user_id=$2 AND g.scoring_status='scored'
 AND ($1::bigint = 0 OR g.chat_id=$1)
 AND ((p.final_status='went_out' AND p.went_out) OR (p.final_status='playing' AND NOT p.went_out))
GROUP BY g.ranking_system
ORDER BY g.ranking_system`

	rows, err := s.pool.Query(ctx, query, chatID, userID)
	if err != nil {
		return ranking.PlayerStats{}, operationError(ctx, "read player stats")
	}
	defer rows.Close()

	var stats ranking.PlayerStats
	found := false
	for rows.Next() {
		var system string
		var avg string
		var score int64
		if err := rows.Scan(&system, &stats.Games, &stats.Wins, &stats.BestPosition, &avg, &score); err != nil {
			return ranking.PlayerStats{}, operationError(ctx, "scan player stats")
		}
		stats.System = groups.RankingSystem(system)
		stats.AvgPosition = avg
		stats.Score = ranking.Units(score)
		found = true
	}
	if err := rows.Err(); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ranking.PlayerStats{}, nil
		}
		return ranking.PlayerStats{}, operationError(ctx, "read player stats")
	}
	rows.Close()

	importedGames, importedScore, err := s.readImportedPlayerStats(ctx, chatID, userID)
	if err != nil {
		return ranking.PlayerStats{}, err
	}
	if importedGames > 0 {
		importedWins := importedScore / 100
		switch {
		case !found:
			stats.System = groups.Legacy
			stats.Games = importedGames
			stats.Wins = importedWins
			stats.Score = ranking.Units(importedScore)
		case stats.System == groups.Legacy:
			stats.Games += importedGames
			stats.Wins += importedWins
			stats.Score += ranking.Units(importedScore)
		}
	}
	return stats, nil
}
