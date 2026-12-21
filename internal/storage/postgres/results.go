package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var _ ranking.Repository = (*Store)(nil)

// valuesClause builds "($1,$2),($3,$4)" style placeholders for a multi-row
// INSERT with rows rows of cols columns each.
func valuesClause(rows, cols int) string {
	var sb strings.Builder
	n := 0
	for r := 0; r < rows; r++ {
		if r > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('(')
		for c := 0; c < cols; c++ {
			if c > 0 {
				sb.WriteByte(',')
			}
			n++
			fmt.Fprintf(&sb, "$%d", n)
		}
		sb.WriteByte(')')
	}
	return sb.String()
}

// batchWrite is one queued statement of the result write batch. check, when
// set, validates the command tag (rows affected) after execution.
type batchWrite struct {
	op    string
	sql   string
	args  []any
	check func(pgconn.CommandTag) error
}

// RecordCompletedGame is synchronous. A successful return means COMMIT succeeded.
// Retrying after an indeterminate commit uses the same GameID and payload hash.
//
// The database may be a long round trip away, so the whole recording is two
// pipelined batches inside one transaction — locks/reads, then writes —
// instead of one sequential round trip per statement and per player. The
// statements, their order, the transaction and the idempotency semantics are
// exactly what the sequential version did; only the waiting changed.
func (s *Store) RecordCompletedGame(ctx context.Context, result ranking.Result) (ranking.Commit, error) {
	r := result.Clone()
	if r.RoomType == "" {
		r.RoomType = ranking.RoomGroup
	}
	if err := r.Validate(); err != nil {
		return ranking.Commit{}, err
	}
	hash, err := r.Hash()
	if err != nil {
		return ranking.Commit{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ranking.Commit{}, operationError(ctx, "begin result")
	}
	defer rollback(tx)

	// Read batch: serialize retries even when there is no group row to lock,
	// lock the group row, and check idempotency — pipelined in one flush.
	reads := &pgx.Batch{}
	// Serialize retries even when there is no group row to lock.
	reads.Queue(`SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, r.GameID)
	if r.RoomType == ranking.RoomGroup {
		reads.Queue(`SELECT ranking_system FROM group_configs WHERE chat_id=$1 FOR UPDATE`, r.ChatID)
	}
	reads.Queue(`SELECT payload_hash,scoring_status FROM completed_games WHERE game_id=$1`, r.GameID)
	br := tx.SendBatch(ctx, reads)
	if _, err = br.Exec(); err != nil {
		_ = br.Close()
		return ranking.Commit{}, operationError(ctx, "lock result identity")
	}
	var system string
	if r.RoomType == ranking.RoomGroup {
		if err = br.QueryRow().Scan(&system); err != nil {
			_ = br.Close()
			return ranking.Commit{}, operationError(ctx, "lock result group")
		}
	}
	var storedHash, status string
	err = br.QueryRow().Scan(&storedHash, &status)
	if closeErr := br.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		if storedHash != hash {
			return ranking.Commit{}, ranking.ErrConflict
		}
		// No writes are needed for a confirmed identical retry.
		return ranking.Commit{AlreadyPersisted: true, Scored: status == ranking.StatusScored}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ranking.Commit{}, operationError(ctx, "check result idempotency")
	}
	status = r.ScoringStatus()
	scored := status == ranking.StatusScored
	if scored && r.RoomType == ranking.RoomGroup && system != string(r.RankingSystem) {
		return ranking.Commit{}, ranking.ErrNeedsProductDecision
	}
	var policy any
	var scoredAt any
	if r.PolicyVersion != "" {
		policy = r.PolicyVersion
	}
	if scored {
		scoredAt = r.FinishedAt
	}
	// ON CONFLICT also covers accidental reuse of a GameID in different chats.
	var chat any
	if r.RoomType == ranking.RoomGroup || r.RoomType == ranking.RoomDuel {
		chat = r.ChatID
	}
	slices.SortFunc(r.Players, func(a, b ranking.Player) int {
		if a.UserID < b.UserID {
			return -1
		}
		if a.UserID > b.UserID {
			return 1
		}
		return 0
	})
	duel := r.RoomType == ranking.RoomDuel

	writes := []batchWrite{{
		op: "insert completed game",
		sql: `INSERT INTO completed_games(game_id,chat_id,game_mode,ranking_system,config_revision,started_at,finished_at,final_revision,finish_reason,payload_hash,participant_count,scoring_status,policy_version,scored_at,origin,room_type)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT(game_id) DO NOTHING`,
		args: []any{r.GameID, chat, r.GameMode, r.RankingSystem, r.ConfigRevision, r.StartedAt, r.FinishedAt, int64(r.FinalRevision), r.FinishReason, hash, len(r.Players), status, policy, scoredAt, resultOrigin(r.Origin), r.RoomType},
		check: func(tag pgconn.CommandTag) error {
			if tag.RowsAffected() == 0 {
				return ranking.ErrConflict
			}
			return nil
		},
	}}
	if duel {
		writes = append(writes, x1DuelWrites(r)...)
	}
	if r.RoomType == ranking.RoomGroup {
		var args []any
		rows := 0
		for _, p := range r.Players {
			if p.LastSeenAt.IsZero() {
				continue
			}
			var username any
			if p.Username != "" {
				username = p.Username
			}
			args = append(args, r.ChatID, p.UserID, p.DisplayName, username, p.LastSeenAt)
			rows++
		}
		if rows > 0 {
			writes = append(writes, batchWrite{
				op: "observe result user",
				sql: `INSERT INTO known_group_users(chat_id,user_id,display_name,username,last_seen_at) VALUES` + valuesClause(rows, 5) + `
 ON CONFLICT(chat_id,user_id) DO UPDATE SET display_name=EXCLUDED.display_name,username=EXCLUDED.username,last_seen_at=EXCLUDED.last_seen_at
 WHERE EXCLUDED.last_seen_at>=known_group_users.last_seen_at`,
				args: args,
			})
		}
	}
	{
		args := make([]any, 0, len(r.Players)*11)
		for _, p := range r.Players {
			var position, score, username any
			if p.Position > 0 {
				position = p.Position
			}
			if r.PolicyVersion != "" {
				score = int64(p.Score)
			}
			if p.Username != "" {
				username = p.Username
			}
			args = append(args, r.GameID, p.UserID, p.DisplayName, username, p.FinalStatus, position, p.WentOut, score, p.JoinedAfterStart, p.LeaveCount, p.ReentryCount)
		}
		writes = append(writes, batchWrite{
			op: "insert result player",
			sql: `INSERT INTO completed_game_players(game_id,user_id,observed_name,username,final_status,position,went_out,score_units,joined_after_start,leave_count,reentry_count)
 VALUES` + valuesClause(len(r.Players), 11),
			args: args,
		})
	}
	if scored && !duel {
		var eligible []ranking.Player
		for _, p := range r.Players {
			if p.Eligible() {
				eligible = append(eligible, p)
			}
		}
		if len(eligible) > 0 && r.RoomType == ranking.RoomFree {
			args := make([]any, 0, len(eligible)*7)
			for _, p := range eligible {
				wins := 0
				if p.Position == 1 {
					wins = 1
				}
				args = append(args, p.UserID, r.RankingSystem, int64(p.Score), 1, wins, p.DisplayName, r.FinishedAt)
			}
			writes = append(writes, batchWrite{
				op: "update individual score",
				sql: `INSERT INTO player_individual_stats(user_id,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES` + valuesClause(len(eligible), 7) + ` ON CONFLICT(user_id,ranking_system) DO UPDATE SET
 score_units=player_individual_stats.score_units+EXCLUDED.score_units,completed_games=player_individual_stats.completed_games+1,wins=player_individual_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_individual_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_individual_stats.display_name END,
 last_finished_at=GREATEST(player_individual_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()`,
				args: args,
			})
		}
		if len(eligible) > 0 && r.RoomType == ranking.RoomGroup {
			// The WHERE guard skips rows whose stored ranking system
			// differs; a short row count is the product-decision signal,
			// exactly as the per-player RowsAffected check was.
			guard := func() func(pgconn.CommandTag) error {
				return func(tag pgconn.CommandTag) error {
					if tag.RowsAffected() != int64(len(eligible)) {
						return ranking.ErrNeedsProductDecision
					}
					return nil
				}
			}
			args := make([]any, 0, len(eligible)*8)
			for _, p := range eligible {
				wins := 0
				if p.Position == 1 {
					wins = 1
				}
				args = append(args, r.ChatID, p.UserID, r.RankingSystem, int64(p.Score), 1, wins, p.DisplayName, r.FinishedAt)
			}
			writes = append(writes, batchWrite{
				op: "update ranking",
				sql: `INSERT INTO player_group_stats(chat_id,user_id,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES` + valuesClause(len(eligible), 8) + ` ON CONFLICT(chat_id,user_id) DO UPDATE SET
 score_units=player_group_stats.score_units+EXCLUDED.score_units,completed_games=player_group_stats.completed_games+1,wins=player_group_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_stats.display_name END,
 last_finished_at=GREATEST(player_group_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()
 WHERE player_group_stats.ranking_system=EXCLUDED.ranking_system`,
				args:  args,
				check: guard(),
			})
			monthStart := ranking.MonthDateString(r.FinishedAt)
			args = make([]any, 0, len(eligible)*9)
			for _, p := range eligible {
				wins := 0
				if p.Position == 1 {
					wins = 1
				}
				args = append(args, r.ChatID, p.UserID, monthStart, r.RankingSystem, int64(p.Score), 1, wins, p.DisplayName, r.FinishedAt)
			}
			writes = append(writes, batchWrite{
				op: "update monthly ranking",
				sql: `INSERT INTO player_group_monthly_stats(chat_id,user_id,month_start,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES` + valuesClause(len(eligible), 9) + ` ON CONFLICT(chat_id,user_id,month_start) DO UPDATE SET
 score_units=player_group_monthly_stats.score_units+EXCLUDED.score_units,completed_games=player_group_monthly_stats.completed_games+1,wins=player_group_monthly_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_monthly_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_monthly_stats.display_name END,
 last_finished_at=GREATEST(player_group_monthly_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()
 WHERE player_group_monthly_stats.ranking_system=EXCLUDED.ranking_system`,
				args:  args,
				check: guard(),
			})
		}
	}

	// Write batch: every statement above pipelined in one flush, still inside
	// the same transaction, so a failure anywhere rolls everything back.
	batch := &pgx.Batch{}
	for _, w := range writes {
		batch.Queue(w.sql, w.args...)
	}
	br = tx.SendBatch(ctx, batch)
	var firstErr error
	for _, w := range writes {
		tag, execErr := br.Exec()
		if firstErr != nil {
			continue
		}
		switch {
		case execErr != nil:
			firstErr = operationError(ctx, w.op)
		case w.check != nil:
			// Sentinel errors (conflict, product decision) pass through
			// unwrapped, as they did in the sequential version.
			firstErr = w.check(tag)
		}
	}
	if err = br.Close(); firstErr == nil {
		firstErr = err
	}
	if firstErr != nil {
		return ranking.Commit{}, firstErr
	}
	if err = tx.Commit(ctx); err != nil {
		return ranking.Commit{}, operationError(ctx, "commit result")
	}
	return ranking.Commit{Scored: scored}, nil
}

// x1DuelWrites returns the duel bookkeeping statements for the write batch,
// or nil when the duel does not count (unfinished or ineligible players).
func x1DuelWrites(r ranking.Result) []batchWrite {
	if r.FinishReason != "completed" || len(r.Players) != 2 {
		return nil
	}
	var winner, loser ranking.Player
	for _, p := range r.Players {
		if !p.Eligible() {
			return nil
		}
		switch p.Position {
		case 1:
			winner = p
		case 2:
			loser = p
		}
	}
	if winner.UserID == 0 || loser.UserID == 0 {
		return nil
	}
	userA, userB := winner.UserID, loser.UserID
	nameA, nameB := winner.DisplayName, loser.DisplayName
	winsA, winsB := int64(1), int64(0)
	if userA > userB {
		userA, userB = userB, userA
		nameA, nameB = nameB, nameA
		winsA, winsB = winsB, winsA
	}
	return []batchWrite{
		{
			op:   "record x1 match",
			sql:  `INSERT INTO x1_matches(game_id,chat_id,user_a,user_b,winner_id,finished_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(game_id) DO NOTHING`,
			args: []any{r.GameID, r.ChatID, userA, userB, winner.UserID, r.FinishedAt},
		},
		{
			op: "update x1 duel stats",
			sql: `INSERT INTO x1_duel_stats(user_a,user_b,name_a,name_b,wins_a,wins_b,last_finished_at)
 VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(user_a,user_b) DO UPDATE SET
  name_a=EXCLUDED.name_a, name_b=EXCLUDED.name_b,
  wins_a=x1_duel_stats.wins_a+EXCLUDED.wins_a, wins_b=x1_duel_stats.wins_b+EXCLUDED.wins_b,
  last_finished_at=GREATEST(x1_duel_stats.last_finished_at,EXCLUDED.last_finished_at), updated_at=now()`,
			args: []any{userA, userB, nameA, nameB, winsA, winsB, r.FinishedAt},
		},
	}
}

func resultOrigin(origin string) string {
	if origin == "webapp" || origin == "x1" {
		return origin
	}
	return "inline"
}
