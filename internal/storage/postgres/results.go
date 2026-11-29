package postgres

import (
	"context"
	"errors"
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/jackc/pgx/v5"
	"slices"
)

var _ ranking.Repository = (*Store)(nil)

// RecordCompletedGame is synchronous. A successful return means COMMIT succeeded.
// Retrying after an indeterminate commit uses the same GameID and payload hash.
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
	// Serialize retries even when there is no group row to lock.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, r.GameID); err != nil {
		return ranking.Commit{}, operationError(ctx, "lock result identity")
	}
	var system string
	if r.RoomType == ranking.RoomGroup {
		if err = tx.QueryRow(ctx, `SELECT ranking_system FROM group_configs WHERE chat_id=$1 FOR UPDATE`, r.ChatID).Scan(&system); err != nil {
			return ranking.Commit{}, operationError(ctx, "lock result group")
		}
	}
	var storedHash, status string
	err = tx.QueryRow(ctx, `SELECT payload_hash,scoring_status FROM completed_games WHERE game_id=$1`, r.GameID).Scan(&storedHash, &status)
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
	tag, err := tx.Exec(ctx, `INSERT INTO completed_games(game_id,chat_id,game_mode,ranking_system,config_revision,started_at,finished_at,final_revision,finish_reason,payload_hash,participant_count,scoring_status,policy_version,scored_at,origin,room_type)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT(game_id) DO NOTHING`, r.GameID, chat, r.GameMode, r.RankingSystem, r.ConfigRevision, r.StartedAt, r.FinishedAt, int64(r.FinalRevision), r.FinishReason, hash, len(r.Players), status, policy, scoredAt, resultOrigin(r.Origin), r.RoomType)
	if err != nil {
		return ranking.Commit{}, operationError(ctx, "insert completed game")
	}
	if tag.RowsAffected() == 0 {
		return ranking.Commit{}, ranking.ErrConflict
	}
	duel := r.RoomType == ranking.RoomDuel
	if duel {
		if err := recordX1Duel(ctx, tx, r); err != nil {
			return ranking.Commit{}, err
		}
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
	for _, p := range r.Players {
		if r.RoomType == ranking.RoomGroup && !p.LastSeenAt.IsZero() {
			if err = observeGroupUser(ctx, tx, groups.KnownUser{ChatID: r.ChatID, UserID: p.UserID, DisplayName: p.DisplayName, Username: p.Username, LastSeenAt: p.LastSeenAt}); err != nil {
				return ranking.Commit{}, operationError(ctx, "observe result user")
			}
		}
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
		if _, err = tx.Exec(ctx, `INSERT INTO completed_game_players(game_id,user_id,observed_name,username,final_status,position,went_out,score_units,joined_after_start,leave_count,reentry_count)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, r.GameID, p.UserID, p.DisplayName, username, p.FinalStatus, position, p.WentOut, score, p.JoinedAfterStart, p.LeaveCount, p.ReentryCount); err != nil {
			return ranking.Commit{}, operationError(ctx, "insert result player")
		}
		if !scored || !p.Eligible() || duel {
			continue
		}
		wins := 0
		if p.Position == 1 {
			wins = 1
		}
		if r.RoomType == ranking.RoomFree {
			tag, err = tx.Exec(ctx, `INSERT INTO player_individual_stats(user_id,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES($1,$2,$3,1,$4,$5,$6) ON CONFLICT(user_id,ranking_system) DO UPDATE SET
 score_units=player_individual_stats.score_units+EXCLUDED.score_units,completed_games=player_individual_stats.completed_games+1,wins=player_individual_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_individual_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_individual_stats.display_name END,
 last_finished_at=GREATEST(player_individual_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()`, p.UserID, r.RankingSystem, int64(p.Score), wins, p.DisplayName, r.FinishedAt)
			if err != nil {
				return ranking.Commit{}, operationError(ctx, "update individual score")
			}
			continue
		}
		tag, err = tx.Exec(ctx, `INSERT INTO player_group_stats(chat_id,user_id,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES($1,$2,$3,$4,1,$5,$6,$7) ON CONFLICT(chat_id,user_id) DO UPDATE SET
 score_units=player_group_stats.score_units+EXCLUDED.score_units,completed_games=player_group_stats.completed_games+1,wins=player_group_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_stats.display_name END,
 last_finished_at=GREATEST(player_group_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()
 WHERE player_group_stats.ranking_system=EXCLUDED.ranking_system`, r.ChatID, p.UserID, r.RankingSystem, int64(p.Score), wins, p.DisplayName, r.FinishedAt)
		if err != nil {
			return ranking.Commit{}, operationError(ctx, "update ranking")
		}
		if tag.RowsAffected() != 1 {
			return ranking.Commit{}, ranking.ErrNeedsProductDecision
		}
		monthStart := ranking.MonthDateString(r.FinishedAt)
		tagMonthly, err := tx.Exec(ctx, `INSERT INTO player_group_monthly_stats(chat_id,user_id,month_start,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES($1,$2,$3,$4,$5,1,$6,$7,$8) ON CONFLICT(chat_id,user_id,month_start) DO UPDATE SET
 score_units=player_group_monthly_stats.score_units+EXCLUDED.score_units,completed_games=player_group_monthly_stats.completed_games+1,wins=player_group_monthly_stats.wins+EXCLUDED.wins,
 display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_monthly_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_monthly_stats.display_name END,
 last_finished_at=GREATEST(player_group_monthly_stats.last_finished_at,EXCLUDED.last_finished_at),updated_at=now()
 WHERE player_group_monthly_stats.ranking_system=EXCLUDED.ranking_system`, r.ChatID, p.UserID, monthStart, r.RankingSystem, int64(p.Score), wins, p.DisplayName, r.FinishedAt)
		if err != nil {
			return ranking.Commit{}, operationError(ctx, "update monthly ranking")
		}
		if tagMonthly.RowsAffected() != 1 {
			return ranking.Commit{}, ranking.ErrNeedsProductDecision
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return ranking.Commit{}, operationError(ctx, "commit result")
	}
	return ranking.Commit{Scored: scored}, nil
}

func recordX1Duel(ctx context.Context, tx pgx.Tx, r ranking.Result) error {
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
	if _, err := tx.Exec(ctx, `INSERT INTO x1_matches(game_id,chat_id,user_a,user_b,winner_id,finished_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(game_id) DO NOTHING`, r.GameID, r.ChatID, userA, userB, winner.UserID, r.FinishedAt); err != nil {
		return operationError(ctx, "record x1 match")
	}
	_, err := tx.Exec(ctx, `INSERT INTO x1_duel_stats(user_a,user_b,name_a,name_b,wins_a,wins_b,last_finished_at)
 VALUES($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(user_a,user_b) DO UPDATE SET
  name_a=EXCLUDED.name_a, name_b=EXCLUDED.name_b,
  wins_a=x1_duel_stats.wins_a+EXCLUDED.wins_a, wins_b=x1_duel_stats.wins_b+EXCLUDED.wins_b,
  last_finished_at=GREATEST(x1_duel_stats.last_finished_at,EXCLUDED.last_finished_at), updated_at=now()`,
		userA, userB, nameA, nameB, winsA, winsB, r.FinishedAt)
	if err != nil {
		return operationError(ctx, "update x1 duel stats")
	}
	return nil
}

func resultOrigin(origin string) string {
	if origin == "webapp" || origin == "x1" {
		return origin
	}
	return "inline"
}
