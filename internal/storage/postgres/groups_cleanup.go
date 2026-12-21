package postgres

import (
	"context"
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/jackc/pgx/v5"
)

// Group-scoped tables, inventoried from the migrations. Every row a group
// owns hangs off group_configs(chat_id):
//
//	group_configs               the group itself (config, title, installer)
//	player_group_stats          group ranking, all time
//	player_group_monthly_stats  group ranking, per month
//	completed_games             finished games played in the group
//	completed_game_players      participants of those games (via game_id)
//	ranking_imports             ranking imports staged for the group
//	ranking_import_entries      import lines (via import_id)
//	x1_matches                  duel rows recorded in the group
//	known_group_users           directory of users seen in the group
//
// Deliberately NOT touched, because they are the player's global history
// and survive the group: player_individual_stats, x1_duel_stats and
// global_settings. Free-room completed_games have chat_id NULL and are
// likewise untouched. Deleting completed_games therefore erases only the
// group's own record; the points players earned already live in the global
// tables and stay.

// DeleteGroupData erases every group-scoped row for chatID in one
// transaction, children before parents so foreign keys hold at each step.
// It is idempotent: a group with no rows left deletes zero rows.
func (s *Store) DeleteGroupData(ctx context.Context, chatID int64) (groups.GroupDataCounts, error) {
	var counts groups.GroupDataCounts
	if chatID == 0 {
		return counts, groups.ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return counts, operationError(ctx, "delete group data")
	}
	defer rollback(tx)

	steps := []struct {
		sql string
		dst *int64
	}{
		{`DELETE FROM ranking_import_entries
		  WHERE import_id IN (SELECT import_id FROM ranking_imports WHERE chat_id = $1)`, &counts.RankingImportEntries},
		{`DELETE FROM ranking_imports WHERE chat_id = $1`, &counts.RankingImports},
		{`DELETE FROM x1_matches WHERE chat_id = $1`, &counts.X1Matches},
		{`DELETE FROM completed_game_players
		  WHERE game_id IN (SELECT game_id FROM completed_games WHERE chat_id = $1)`, &counts.CompletedGamePlayers},
		{`DELETE FROM completed_games WHERE chat_id = $1`, &counts.CompletedGames},
		{`DELETE FROM player_group_monthly_stats WHERE chat_id = $1`, &counts.MonthlyStats},
		{`DELETE FROM player_group_stats WHERE chat_id = $1`, &counts.GroupStats},
		{`DELETE FROM known_group_users WHERE chat_id = $1`, &counts.KnownGroupUsers},
		{`DELETE FROM group_configs WHERE chat_id = $1`, &counts.Configs},
	}
	for _, step := range steps {
		tag, err := tx.Exec(ctx, step.sql, chatID)
		if err != nil {
			return groups.GroupDataCounts{}, operationError(ctx, "delete group data")
		}
		*step.dst = tag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		return groups.GroupDataCounts{}, operationError(ctx, "delete group data")
	}
	return counts, nil
}

// MigrateGroupData moves every group-scoped row from oldChatID to newChatID
// in one transaction (group upgraded to supergroup). Nothing is deleted:
// the group keeps config and rankings under the new id. Idempotent: when
// the old chat has no config row left (already migrated, or never known)
// it succeeds with zero counts.
func (s *Store) MigrateGroupData(ctx context.Context, oldChatID, newChatID int64) (groups.GroupDataCounts, error) {
	var counts groups.GroupDataCounts
	if oldChatID == 0 || newChatID == 0 || oldChatID == newChatID {
		return counts, groups.ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return counts, operationError(ctx, "migrate group data")
	}
	defer rollback(tx)

	var oldExists, newExists bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM group_configs WHERE chat_id = $1),
		EXISTS(SELECT 1 FROM group_configs WHERE chat_id = $2)`,
		oldChatID, newChatID).Scan(&oldExists, &newExists); err != nil {
		return counts, operationError(ctx, "migrate group data")
	}
	if !oldExists {
		if err := tx.Commit(ctx); err != nil {
			return counts, operationError(ctx, "migrate group data")
		}
		return counts, nil
	}

	if !newExists {
		// Children reference group_configs(chat_id) with no ON UPDATE
		// CASCADE, so the new parent row must exist before children move
		// and the old one goes last. The copy carries every column so the
		// group keeps ranking system, swap setting, installer and title.
		if _, err := tx.Exec(ctx, `INSERT INTO group_configs
			(chat_id, ranking_system, installed_by_user_id, installed_at,
			 installation_update_id, config_revision, created_at, updated_at,
			 title, command_language, swap_hands)
			SELECT $2, ranking_system, installed_by_user_id, installed_at,
			 installation_update_id, config_revision, created_at, updated_at,
			 title, command_language, swap_hands
			FROM group_configs WHERE chat_id = $1`, oldChatID, newChatID); err != nil {
			return counts, operationError(ctx, "migrate group data")
		}
		counts.Configs = 1
	}

	// Rows keyed by chat_id with no uniqueness conflict move directly.
	moves := []struct {
		sql string
		dst *int64
	}{
		{`UPDATE completed_games SET chat_id = $2 WHERE chat_id = $1`, &counts.CompletedGames},
		{`UPDATE x1_matches SET chat_id = $2 WHERE chat_id = $1`, &counts.X1Matches},
	}
	for _, move := range moves {
		tag, err := tx.Exec(ctx, move.sql, oldChatID, newChatID)
		if err != nil {
			return groups.GroupDataCounts{}, operationError(ctx, "migrate group data")
		}
		*move.dst = tag.RowsAffected()
	}
	// completed_game_players and ranking_import_entries hang off their
	// parents, which just moved; they need no update of their own.

	if newExists {
		// The new chat already has rows (e.g. a command landed before the
		// migration service message was processed). Merge instead of
		// failing on primary keys: scores add up, the freshest directory
		// entry wins, and duplicate ranking imports keep the new copy.
		if err := mergeGroupRows(ctx, tx, oldChatID, newChatID, &counts); err != nil {
			return groups.GroupDataCounts{}, operationError(ctx, "migrate group data")
		}
	} else {
		plain := []struct {
			sql string
			dst *int64
		}{
			{`UPDATE player_group_stats SET chat_id = $2 WHERE chat_id = $1`, &counts.GroupStats},
			{`UPDATE player_group_monthly_stats SET chat_id = $2 WHERE chat_id = $1`, &counts.MonthlyStats},
			{`UPDATE ranking_imports SET chat_id = $2 WHERE chat_id = $1`, &counts.RankingImports},
			{`UPDATE known_group_users SET chat_id = $2 WHERE chat_id = $1`, &counts.KnownGroupUsers},
		}
		for _, move := range plain {
			tag, err := tx.Exec(ctx, move.sql, oldChatID, newChatID)
			if err != nil {
				return groups.GroupDataCounts{}, operationError(ctx, "migrate group data")
			}
			*move.dst = tag.RowsAffected()
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM group_configs WHERE chat_id = $1`, oldChatID); err != nil {
		return groups.GroupDataCounts{}, operationError(ctx, "migrate group data")
	}
	if err := tx.Commit(ctx); err != nil {
		return groups.GroupDataCounts{}, operationError(ctx, "migrate group data")
	}
	return counts, nil
}

// mergeGroupRows folds the old chat's keyed rows into the new chat's when
// both exist, then removes the old copies. Counts report old rows folded.
func mergeGroupRows(ctx context.Context, tx pgx.Tx, oldChatID, newChatID int64, counts *groups.GroupDataCounts) error {
	steps := []struct {
		sql string
		dst *int64
	}{
		{`INSERT INTO player_group_stats
			(chat_id, user_id, ranking_system, score_units, completed_games, wins, display_name, last_finished_at, updated_at)
		  SELECT $2, user_id, ranking_system, score_units, completed_games, wins, display_name, last_finished_at, updated_at
		  FROM player_group_stats WHERE chat_id = $1
		  ON CONFLICT (chat_id, user_id) DO UPDATE SET
			score_units = player_group_stats.score_units + EXCLUDED.score_units,
			completed_games = player_group_stats.completed_games + EXCLUDED.completed_games,
			wins = player_group_stats.wins + EXCLUDED.wins,
			display_name = CASE WHEN EXCLUDED.last_finished_at > player_group_stats.last_finished_at
				THEN EXCLUDED.display_name ELSE player_group_stats.display_name END,
			ranking_system = CASE WHEN EXCLUDED.last_finished_at > player_group_stats.last_finished_at
				THEN EXCLUDED.ranking_system ELSE player_group_stats.ranking_system END,
			last_finished_at = GREATEST(player_group_stats.last_finished_at, EXCLUDED.last_finished_at),
			updated_at = now()`, &counts.GroupStats},
		{`DELETE FROM player_group_stats WHERE chat_id = $1`, nil},
		{`INSERT INTO player_group_monthly_stats
			(chat_id, user_id, month_start, ranking_system, score_units, completed_games, wins, display_name, last_finished_at, updated_at)
		  SELECT $2, user_id, month_start, ranking_system, score_units, completed_games, wins, display_name, last_finished_at, updated_at
		  FROM player_group_monthly_stats WHERE chat_id = $1
		  ON CONFLICT (chat_id, user_id, month_start) DO UPDATE SET
			score_units = player_group_monthly_stats.score_units + EXCLUDED.score_units,
			completed_games = player_group_monthly_stats.completed_games + EXCLUDED.completed_games,
			wins = player_group_monthly_stats.wins + EXCLUDED.wins,
			display_name = CASE WHEN EXCLUDED.last_finished_at > player_group_monthly_stats.last_finished_at
				THEN EXCLUDED.display_name ELSE player_group_monthly_stats.display_name END,
			ranking_system = CASE WHEN EXCLUDED.last_finished_at > player_group_monthly_stats.last_finished_at
				THEN EXCLUDED.ranking_system ELSE player_group_monthly_stats.ranking_system END,
			last_finished_at = GREATEST(player_group_monthly_stats.last_finished_at, EXCLUDED.last_finished_at),
			updated_at = now()`, &counts.MonthlyStats},
		{`DELETE FROM player_group_monthly_stats WHERE chat_id = $1`, nil},
		{`INSERT INTO known_group_users (chat_id, user_id, display_name, username, last_seen_at)
		  SELECT $2, user_id, display_name, username, last_seen_at
		  FROM known_group_users WHERE chat_id = $1
		  ON CONFLICT (chat_id, user_id) DO UPDATE SET
			display_name = CASE WHEN EXCLUDED.last_seen_at > known_group_users.last_seen_at
				THEN EXCLUDED.display_name ELSE known_group_users.display_name END,
			username = CASE WHEN EXCLUDED.last_seen_at > known_group_users.last_seen_at
				THEN EXCLUDED.username ELSE known_group_users.username END,
			last_seen_at = GREATEST(known_group_users.last_seen_at, EXCLUDED.last_seen_at)`, &counts.KnownGroupUsers},
		{`DELETE FROM known_group_users WHERE chat_id = $1`, nil},
		// Ranking imports are unique per (chat_id, source_hash): drop old
		// imports the new chat already has, move the rest.
		{`DELETE FROM ranking_import_entries WHERE import_id IN (
			SELECT old.import_id FROM ranking_imports old
			JOIN ranking_imports newer ON newer.chat_id = $2 AND newer.source_hash = old.source_hash
			WHERE old.chat_id = $1)`, nil},
		{`DELETE FROM ranking_imports old USING ranking_imports newer
		  WHERE old.chat_id = $1 AND newer.chat_id = $2 AND newer.source_hash = old.source_hash`, nil},
		{`UPDATE ranking_imports SET chat_id = $2 WHERE chat_id = $1`, &counts.RankingImports},
	}
	for _, step := range steps {
		// pgx rejects unused arguments, and the plain deletes of the old
		// copies reference only $1; pass exactly what each statement uses.
		args := []any{oldChatID, newChatID}
		if !strings.Contains(step.sql, "$2") {
			args = args[:1]
		}
		tag, err := tx.Exec(ctx, step.sql, args...)
		if err != nil {
			return err
		}
		if step.dst != nil {
			*step.dst = tag.RowsAffected()
		}
	}
	return nil
}

// ClearGroupRemoval is a no-op for the durable store: the removal tombstone
// lives only in the in-memory cache wrapper.
func (s *Store) ClearGroupRemoval(context.Context, int64) {}
