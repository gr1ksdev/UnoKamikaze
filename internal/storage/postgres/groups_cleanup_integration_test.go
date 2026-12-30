//go:build integration

package postgres

import (
	"testing"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"time"
)

// seedGroupRows creates one row in every group-scoped table for chatID, plus
// global history for user 7 that must survive any group cleanup.
func seedGroupRows(t *testing.T, s *Store, chatID int64, gameID, importID string) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO group_configs(chat_id, title) VALUES($1, 'Grupo')`, []any{chatID}},
		{`INSERT INTO player_group_stats(chat_id, user_id, ranking_system, score_units, completed_games, wins, display_name, last_finished_at)
		  VALUES($1, 7, 'updated', 10, 2, 1, 'Sete', $2)`, []any{chatID, now}},
		{`INSERT INTO player_group_monthly_stats(chat_id, user_id, month_start, ranking_system, score_units, completed_games, wins, display_name, last_finished_at)
		  VALUES($1, 7, date_trunc('month', $2::timestamptz)::date, 'updated', 10, 2, 1, 'Sete', $2)`, []any{chatID, now}},
		{`INSERT INTO completed_games(game_id, chat_id, game_mode, ranking_system, config_revision, started_at, finished_at,
			final_revision, finish_reason, payload_hash, participant_count, scoring_status, policy_version, scored_at, origin, room_type)
		  VALUES($1, $2, 'caseiro', 'updated', 1, $3, $3, 5, 'completed', 'hash', 2, 'scored', 'v1', $3, 'inline', 'group')`,
			[]any{gameID, chatID, now}},
		{`INSERT INTO completed_game_players(game_id, user_id, observed_name, final_status, position, went_out, score_units, joined_after_start, leave_count, reentry_count)
		  VALUES($1, 7, 'Sete', 'went_out', 1, true, 10, false, 0, 0)`, []any{gameID}},
		{`INSERT INTO ranking_imports(import_id, chat_id, created_by, created_at, source_hash, raw_text, status, month_start)
		  VALUES($1, $2, 7, $3, 'srchash', 'raw', 'staged', date_trunc('month', $3::timestamptz)::date)`,
			[]any{importID, chatID, now}},
		{`INSERT INTO ranking_import_entries(entry_id, import_id, line_number, imported_name, source_score_units, linked_user_id, status)
		  VALUES($1, $2, 1, 'Sete', 10, 7, 'linked')`, []any{importID + "-e1", importID}},
		{`INSERT INTO x1_matches(game_id, chat_id, user_a, user_b, winner_id, finished_at)
		  VALUES($1, $2, 7, 8, 7, $3)`, []any{gameID + "-x1", chatID, now}},
		{`INSERT INTO known_group_users(chat_id, user_id, display_name, last_seen_at)
		  VALUES($1, 7, 'Sete', $2)`, []any{chatID, now}},
		{`INSERT INTO player_individual_stats(user_id, ranking_system, score_units, completed_games, wins, display_name, last_finished_at)
		  VALUES(7, 'updated', 99, 9, 4, 'Sete', $1)
		  ON CONFLICT (user_id, ranking_system) DO NOTHING`, []any{now}},
		{`INSERT INTO x1_duel_stats(user_a, user_b, name_a, name_b, wins_a, wins_b, last_finished_at)
		  VALUES(7, 8, 'Sete', 'Oito', 3, 1, $1)
		  ON CONFLICT (user_a, user_b) DO NOTHING`, []any{now}},
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatalf("seed %q: %v", stmt.sql, err)
		}
	}
}

func countRows(t *testing.T, s *Store, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := s.pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteGroupDataErasesGroupKeepsGlobal(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	seedGroupRows(t, s, -4001, "g-del", "imp-del")
	seedGroupRows(t, s, -4002, "g-keep", "imp-keep")

	counts, err := s.DeleteGroupData(ctx, -4001)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Configs != 1 || counts.GroupStats != 1 || counts.MonthlyStats != 1 ||
		counts.CompletedGames != 1 || counts.CompletedGamePlayers != 1 ||
		counts.RankingImports != 1 || counts.RankingImportEntries != 1 ||
		counts.X1Matches != 1 || counts.KnownGroupUsers != 1 {
		t.Fatalf("unexpected counts %+v", counts)
	}
	for _, table := range []string{
		"group_configs", "player_group_stats", "player_group_monthly_stats",
		"completed_games", "ranking_imports", "x1_matches", "known_group_users",
	} {
		if n := countRows(t, s, "SELECT count(*) FROM "+table+" WHERE chat_id = $1", -4001); n != 0 {
			t.Fatalf("%s still has %d rows for deleted group", table, n)
		}
		if n := countRows(t, s, "SELECT count(*) FROM "+table+" WHERE chat_id = $1", -4002); n != 1 {
			t.Fatalf("%s lost the other group's row: %d", table, n)
		}
	}
	if n := countRows(t, s, `SELECT count(*) FROM completed_game_players WHERE game_id = 'g-del'`); n != 0 {
		t.Fatal("completed_game_players survived group deletion")
	}
	// Global history is untouched.
	if n := countRows(t, s, `SELECT count(*) FROM player_individual_stats WHERE user_id = 7`); n != 1 {
		t.Fatal("global individual stats were deleted")
	}
	if n := countRows(t, s, `SELECT count(*) FROM x1_duel_stats WHERE user_a = 7 AND user_b = 8`); n != 1 {
		t.Fatal("global duel stats were deleted")
	}
	if n := countRows(t, s, `SELECT count(*) FROM global_settings`); n != 1 {
		t.Fatal("global settings were deleted")
	}

	// Idempotent: deleting again succeeds with zero counts.
	counts, err = s.DeleteGroupData(ctx, -4001)
	if err != nil {
		t.Fatal(err)
	}
	if counts != (groups.GroupDataCounts{}) {
		t.Fatalf("second delete counts = %+v, want zero", counts)
	}
}

func TestMigrateGroupDataMovesGroupKeepsGlobal(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	seedGroupRows(t, s, -4003, "g-mig", "imp-mig")
	if _, err := s.pool.Exec(ctx,
		`UPDATE group_configs SET ranking_system = 'legacy', swap_hands = 'off', title = 'Antigo' WHERE chat_id = -4003`); err != nil {
		t.Fatal(err)
	}

	counts, err := s.MigrateGroupData(ctx, -4003, -1004003)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Configs != 1 || counts.GroupStats != 1 || counts.CompletedGames != 1 {
		t.Fatalf("unexpected counts %+v", counts)
	}
	cfg, err := s.GetOrCreateGroupConfig(ctx, -1004003)
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.RankingSystem) != "legacy" || string(cfg.SwapHands) != "off" {
		t.Fatalf("migrated config lost settings: %+v", cfg)
	}
	for _, table := range []string{
		"group_configs", "player_group_stats", "player_group_monthly_stats",
		"completed_games", "ranking_imports", "x1_matches", "known_group_users",
	} {
		if n := countRows(t, s, "SELECT count(*) FROM "+table+" WHERE chat_id = $1", -4003); n != 0 {
			t.Fatalf("%s still has rows under old chat id", table)
		}
		if n := countRows(t, s, "SELECT count(*) FROM "+table+" WHERE chat_id = $1", -1004003); n != 1 {
			t.Fatalf("%s did not move to new chat id: %d", table, n)
		}
	}
	if n := countRows(t, s, `SELECT count(*) FROM player_individual_stats WHERE user_id = 7`); n != 1 {
		t.Fatal("global individual stats changed by migration")
	}

	// Idempotent: the twin service message migrates nothing.
	counts, err = s.MigrateGroupData(ctx, -4003, -1004003)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Configs != 0 || counts.GroupStats != 0 {
		t.Fatalf("second migrate counts = %+v, want zero", counts)
	}
}

func TestMigrateGroupDataMergesWhenNewChatExists(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	seedGroupRows(t, s, -4004, "g-old", "imp-old")
	seedGroupRows(t, s, -1004004, "g-new", "imp-new")

	if _, err := s.MigrateGroupData(ctx, -4004, -1004004); err != nil {
		t.Fatal(err)
	}
	// Scores from both sides add up instead of colliding.
	var score int64
	if err := s.pool.QueryRow(ctx,
		`SELECT score_units FROM player_group_stats WHERE chat_id = -1004004 AND user_id = 7`).Scan(&score); err != nil {
		t.Fatal(err)
	}
	if score != 20 {
		t.Fatalf("merged score = %d, want 20", score)
	}
	if n := countRows(t, s, `SELECT count(*) FROM completed_games WHERE chat_id = -1004004`); n != 2 {
		t.Fatalf("completed games after merge = %d, want 2", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM group_configs WHERE chat_id = -4004`); n != 0 {
		t.Fatal("old config survived merge")
	}
}
