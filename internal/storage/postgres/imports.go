package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/gr1ksdev/UnoKamikaze/internal/ranking"
	"github.com/gr1ksdev/UnoKamikaze/internal/rankingimport"
	"github.com/jackc/pgx/v5"
)

var _ rankingimport.Repository = (*Store)(nil)

func (s *Store) StageImport(ctx context.Context, source rankingimport.Import) (rankingimport.Import, error) {
	parsed, err := rankingimport.Parse(source.ChatID, source.CreatedBy, source.RawText, source.CreatedAt)
	if err != nil {
		return rankingimport.Import{}, err
	}
	if source.ID != "" {
		parsed.ID = source.ID
	}
	if !source.CreatedAt.IsZero() {
		parsed.CreatedAt = source.CreatedAt.UTC()
		parsed.MonthStart = ranking.MonthStart(parsed.CreatedAt)
	}
	if !source.MonthStart.IsZero() {
		parsed.MonthStart = ranking.MonthStart(source.MonthStart)
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "begin import")
	}
	defer rollback(tx)

	if _, err := tx.Exec(ctx, `INSERT INTO group_configs(chat_id) VALUES($1) ON CONFLICT(chat_id) DO NOTHING`, parsed.ChatID); err != nil {
		return rankingimport.Import{}, operationError(ctx, "ensure import group")
	}

	monthStr := ranking.MonthDateString(parsed.MonthStart)
	tag, err := tx.Exec(ctx, `INSERT INTO ranking_imports(import_id,chat_id,created_by,created_at,month_start,source_hash,raw_text)
 VALUES($1,$2,$3,$4,$5::date,$6,$7) ON CONFLICT(chat_id,source_hash) DO NOTHING`,
		parsed.ID, parsed.ChatID, parsed.CreatedBy, parsed.CreatedAt, monthStr, parsed.Hash, parsed.RawText)
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "stage import")
	}

	if tag.RowsAffected() == 0 {
		loaded, err := loadImportByHashTx(ctx, tx, parsed.ChatID, parsed.Hash)
		if err != nil {
			return rankingimport.Import{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return rankingimport.Import{}, operationError(ctx, "commit import")
		}
		return loaded, nil
	}

	for _, e := range parsed.Entries {
		var parseError any
		if e.Error != "" {
			parseError = e.Error
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ranking_import_entries(entry_id,import_id,line_number,imported_name,source_score_units,status,parse_error)
 VALUES($1,$2,$3,$4,$5,$6,$7)`,
			e.ID, parsed.ID, e.Line, e.ImportedName, int64(e.Score), string(e.Status), parseError); err != nil {
			return rankingimport.Import{}, operationError(ctx, "stage import entry")
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return rankingimport.Import{}, operationError(ctx, "commit import")
	}
	return parsed, nil
}

func (s *Store) LatestImport(ctx context.Context, chatID int64) (rankingimport.Import, error) {
	if chatID == 0 {
		return rankingimport.Import{}, rankingimport.ErrInvalid
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "begin latest import")
	}
	defer rollback(tx)

	var importID string
	err = tx.QueryRow(ctx, `SELECT import_id FROM ranking_imports WHERE chat_id=$1 ORDER BY created_at DESC LIMIT 1`, chatID).Scan(&importID)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.Import{}, rankingimport.ErrNotFound
	}
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "read latest import")
	}
	imp, err := loadImportTx(ctx, tx, chatID, importID, false)
	if err != nil {
		return rankingimport.Import{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rankingimport.Import{}, operationError(ctx, "commit latest import")
	}
	return imp, nil
}

func (s *Store) DiscardStagedImport(ctx context.Context, chatID int64, importID string) error {
	if chatID == 0 || importID == "" {
		return rankingimport.ErrInvalid
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return operationError(ctx, "begin discard import")
	}
	defer rollback(tx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM ranking_imports WHERE import_id=$1 AND chat_id=$2 FOR UPDATE`, importID, chatID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.ErrNotFound
	}
	if err != nil {
		return operationError(ctx, "lock import to discard")
	}
	if status == string(rankingimport.ImportApplied) {
		return rankingimport.ErrAlreadyApplied
	}
	var anyApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ranking_import_entries WHERE import_id=$1 AND applied_at IS NOT NULL)`, importID).Scan(&anyApplied); err != nil {
		return operationError(ctx, "check applied import entries")
	}
	if anyApplied {
		return rankingimport.ErrAlreadyApplied
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ranking_import_entries WHERE import_id=$1`, importID); err != nil {
		return operationError(ctx, "delete staged import entries")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ranking_imports WHERE import_id=$1`, importID); err != nil {
		return operationError(ctx, "delete staged import")
	}
	if err := tx.Commit(ctx); err != nil {
		return operationError(ctx, "commit discard import")
	}
	return nil
}

func (s *Store) ApplyImport(ctx context.Context, req rankingimport.ApplyRequest) (rankingimport.ApplyResult, error) {
	return s.applyOrReconcileImport(ctx, req.ChatID, req.ImportID, req.ResetUpdatedToLegacy, req.Now)
}

func (s *Store) ReconcileImport(ctx context.Context, chatID int64, importID string, now time.Time) (rankingimport.ApplyResult, error) {
	return s.applyOrReconcileImport(ctx, chatID, importID, false, now)
}

func (s *Store) applyOrReconcileImport(ctx context.Context, chatID int64, importID string, resetUpdatedToLegacy bool, now time.Time) (rankingimport.ApplyResult, error) {
	if chatID == 0 || importID == "" {
		return rankingimport.ApplyResult{}, rankingimport.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "begin apply import")
	}
	defer rollback(tx)

	var currentSystem string
	err = tx.QueryRow(ctx, `SELECT ranking_system FROM group_configs WHERE chat_id=$1 FOR UPDATE`, chatID).Scan(&currentSystem)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.ApplyResult{}, rankingimport.ErrNotFound
	}
	if err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "lock group for import")
	}

	imp, err := loadImportTx(ctx, tx, chatID, importID, true)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}

	groupConverted := false
	deletedExisting := false
	if currentSystem == string(groups.Updated) {
		if !resetUpdatedToLegacy {
			return rankingimport.ApplyResult{}, rankingimport.ErrConfirmationRequired
		}
		deletedExisting, err = resetGroupUpdatedDataTx(ctx, tx, chatID)
		if err != nil {
			return rankingimport.ApplyResult{}, err
		}
		groupConverted = true
	} else if currentSystem != string(groups.Legacy) {
		return rankingimport.ApplyResult{}, ranking.ErrNeedsProductDecision
	}

	knownUsers, err := knownGroupUsersTx(ctx, tx, chatID)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}
	nameByUser := make(map[int64]string, len(knownUsers))
	for _, u := range knownUsers {
		nameByUser[u.UserID] = u.DisplayName
	}

	reconciled := rankingimport.Reconcile(imp.Entries, knownUsers)
	var newlyApplied []rankingimport.Entry
	for i := range reconciled {
		e := &reconciled[i]
		if e.Status == rankingimport.Invalid || e.AppliedAt != nil {
			continue
		}
		if e.Status == rankingimport.Linked && e.LinkedUserID != nil {
			uid := *e.LinkedUserID
			displayName := nameByUser[uid]
			if displayName == "" {
				displayName = e.ImportedName
			}
			if err := creditImportedEntryTx(ctx, tx, chatID, imp.MonthStart, uid, displayName, e.Score, e.Wins(), now); err != nil {
				return rankingimport.ApplyResult{}, err
			}
			appliedAt := now
			e.AppliedAt = &appliedAt
			if _, err := tx.Exec(ctx, `UPDATE ranking_import_entries SET linked_user_id=$2, status='linked', applied_at=$3 WHERE entry_id=$1`, e.ID, uid, appliedAt); err != nil {
				return rankingimport.ApplyResult{}, operationError(ctx, "mark import entry applied")
			}
			newlyApplied = append(newlyApplied, *e)
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE ranking_import_entries SET linked_user_id=NULL, status=$2 WHERE entry_id=$1`, e.ID, string(e.Status)); err != nil {
			return rankingimport.ApplyResult{}, operationError(ctx, "update import entry status")
		}
	}
	imp.Entries = reconciled

	if allValidApplied(imp.Entries) && imp.Status != rankingimport.ImportApplied {
		appliedAt := now
		if _, err := tx.Exec(ctx, `UPDATE ranking_imports SET status='applied', applied_at=$2 WHERE import_id=$1`, imp.ID, appliedAt); err != nil {
			return rankingimport.ApplyResult{}, operationError(ctx, "mark import applied")
		}
		imp.Status = rankingimport.ImportApplied
		imp.AppliedAt = &appliedAt
	}

	if err := tx.Commit(ctx); err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "commit apply import")
	}
	return rankingimport.Summarize(imp, newlyApplied, groupConverted, deletedExisting), nil
}

func (s *Store) LinkEntry(ctx context.Context, chatID int64, importID string, line int, user groups.KnownUser, now time.Time) (rankingimport.ApplyResult, error) {
	if chatID == 0 || importID == "" || line <= 0 || user.UserID <= 0 {
		return rankingimport.ApplyResult{}, rankingimport.ErrInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	user.ChatID = chatID
	if user.LastSeenAt.IsZero() {
		user.LastSeenAt = now
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "begin link import entry")
	}
	defer rollback(tx)

	var currentSystem string
	err = tx.QueryRow(ctx, `SELECT ranking_system FROM group_configs WHERE chat_id=$1 FOR UPDATE`, chatID).Scan(&currentSystem)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.ApplyResult{}, rankingimport.ErrNotFound
	}
	if err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "lock group for link")
	}
	if currentSystem == string(groups.Updated) {
		return rankingimport.ApplyResult{}, rankingimport.ErrConfirmationRequired
	}
	if currentSystem != string(groups.Legacy) {
		return rankingimport.ApplyResult{}, ranking.ErrNeedsProductDecision
	}

	if err := observeGroupUser(ctx, tx, user); err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "observe linked user")
	}

	imp, err := loadImportTx(ctx, tx, chatID, importID, true)
	if err != nil {
		return rankingimport.ApplyResult{}, err
	}

	targetIdx := -1
	for i := range imp.Entries {
		if imp.Entries[i].Line == line {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return rankingimport.ApplyResult{}, rankingimport.ErrEntryNotFound
	}
	e := &imp.Entries[targetIdx]
	if e.Status == rankingimport.Invalid {
		return rankingimport.ApplyResult{}, rankingimport.ErrInvalid
	}
	if e.AppliedAt != nil {
		return rankingimport.ApplyResult{}, rankingimport.ErrAlreadyApplied
	}

	displayName := user.DisplayName
	if displayName == "" {
		displayName = e.ImportedName
	}
	if err := creditImportedEntryTx(ctx, tx, chatID, imp.MonthStart, user.UserID, displayName, e.Score, e.Wins(), now); err != nil {
		return rankingimport.ApplyResult{}, err
	}
	appliedAt := now
	uid := user.UserID
	e.LinkedUserID = &uid
	e.Status = rankingimport.Linked
	e.AppliedAt = &appliedAt
	if _, err := tx.Exec(ctx, `UPDATE ranking_import_entries SET linked_user_id=$2, status='linked', applied_at=$3 WHERE entry_id=$1`, e.ID, uid, appliedAt); err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "link import entry")
	}

	if allValidApplied(imp.Entries) && imp.Status != rankingimport.ImportApplied {
		if _, err := tx.Exec(ctx, `UPDATE ranking_imports SET status='applied', applied_at=$2 WHERE import_id=$1`, imp.ID, appliedAt); err != nil {
			return rankingimport.ApplyResult{}, operationError(ctx, "mark import applied")
		}
		imp.Status = rankingimport.ImportApplied
		imp.AppliedAt = &appliedAt
	}

	if err := tx.Commit(ctx); err != nil {
		return rankingimport.ApplyResult{}, operationError(ctx, "commit link import entry")
	}
	return rankingimport.Summarize(imp, []rankingimport.Entry{*e}, false, false), nil
}

func resetGroupUpdatedDataTx(ctx context.Context, tx pgx.Tx, chatID int64) (bool, error) {
	var hadData bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM player_group_stats WHERE chat_id=$1
		UNION ALL
		SELECT 1 FROM player_group_monthly_stats WHERE chat_id=$1
		UNION ALL
		SELECT 1 FROM completed_games WHERE chat_id=$1 AND room_type='group'
	)`, chatID).Scan(&hadData); err != nil {
		return false, operationError(ctx, "check group ranking data")
	}

	if _, err := tx.Exec(ctx, `DELETE FROM completed_game_players WHERE game_id IN (SELECT game_id FROM completed_games WHERE chat_id=$1 AND room_type='group')`, chatID); err != nil {
		return false, operationError(ctx, "delete group game players")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM completed_games WHERE chat_id=$1 AND room_type='group'`, chatID); err != nil {
		return false, operationError(ctx, "delete group completed games")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM player_group_monthly_stats WHERE chat_id=$1`, chatID); err != nil {
		return false, operationError(ctx, "delete group monthly stats")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM player_group_stats WHERE chat_id=$1`, chatID); err != nil {
		return false, operationError(ctx, "delete group stats")
	}
	if _, err := tx.Exec(ctx, `UPDATE group_configs SET ranking_system='legacy', config_revision=config_revision+1, updated_at=now() WHERE chat_id=$1`, chatID); err != nil {
		return false, operationError(ctx, "switch group to legacy ranking")
	}
	return hadData, nil
}

func creditImportedEntryTx(ctx context.Context, tx pgx.Tx, chatID int64, monthStart time.Time, userID int64, displayName string, score ranking.Units, wins int64, at time.Time) error {
	completedGames := wins
	if completedGames < 1 {
		completedGames = 1
	}
	tag, err := tx.Exec(ctx, `INSERT INTO player_group_stats(chat_id,user_id,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES($1,$2,'legacy',$3,$4,$5,$6,$7)
 ON CONFLICT(chat_id,user_id) DO UPDATE SET
  score_units=player_group_stats.score_units+EXCLUDED.score_units,
  completed_games=player_group_stats.completed_games+EXCLUDED.completed_games,
  wins=player_group_stats.wins+EXCLUDED.wins,
  display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_stats.display_name END,
  last_finished_at=GREATEST(player_group_stats.last_finished_at,EXCLUDED.last_finished_at),
  updated_at=now()
 WHERE player_group_stats.ranking_system='legacy'`,
		chatID, userID, int64(score), completedGames, wins, displayName, at)
	if err != nil {
		return operationError(ctx, "credit group stats")
	}
	if tag.RowsAffected() != 1 {
		return ranking.ErrNeedsProductDecision
	}

	monthStr := ranking.MonthDateString(monthStart)
	tagMonthly, err := tx.Exec(ctx, `INSERT INTO player_group_monthly_stats(chat_id,user_id,month_start,ranking_system,score_units,completed_games,wins,display_name,last_finished_at)
 VALUES($1,$2,$3::date,'legacy',$4,$5,$6,$7,$8)
 ON CONFLICT(chat_id,user_id,month_start) DO UPDATE SET
  score_units=player_group_monthly_stats.score_units+EXCLUDED.score_units,
  completed_games=player_group_monthly_stats.completed_games+EXCLUDED.completed_games,
  wins=player_group_monthly_stats.wins+EXCLUDED.wins,
  display_name=CASE WHEN EXCLUDED.last_finished_at>=player_group_monthly_stats.last_finished_at THEN EXCLUDED.display_name ELSE player_group_monthly_stats.display_name END,
  last_finished_at=GREATEST(player_group_monthly_stats.last_finished_at,EXCLUDED.last_finished_at),
  updated_at=now()
 WHERE player_group_monthly_stats.ranking_system='legacy'`,
		chatID, userID, monthStr, int64(score), completedGames, wins, displayName, at)
	if err != nil {
		return operationError(ctx, "credit monthly group stats")
	}
	if tagMonthly.RowsAffected() != 1 {
		return ranking.ErrNeedsProductDecision
	}
	return nil
}

func knownGroupUsersTx(ctx context.Context, tx pgx.Tx, chatID int64) ([]groups.KnownUser, error) {
	rows, err := tx.Query(ctx, `SELECT chat_id,user_id,display_name,COALESCE(username,''),last_seen_at FROM known_group_users WHERE chat_id=$1 ORDER BY user_id`, chatID)
	if err != nil {
		return nil, operationError(ctx, "list known users")
	}
	defer rows.Close()
	var users []groups.KnownUser
	for rows.Next() {
		var u groups.KnownUser
		if err := rows.Scan(&u.ChatID, &u.UserID, &u.DisplayName, &u.Username, &u.LastSeenAt); err != nil {
			return nil, operationError(ctx, "read known user")
		}
		users = append(users, u)
	}
	if rows.Err() != nil {
		return nil, operationError(ctx, "list known users")
	}
	return users, nil
}

func loadImportByHashTx(ctx context.Context, tx pgx.Tx, chatID int64, hash string) (rankingimport.Import, error) {
	var importID string
	err := tx.QueryRow(ctx, `SELECT import_id FROM ranking_imports WHERE chat_id=$1 AND source_hash=$2`, chatID, hash).Scan(&importID)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.Import{}, rankingimport.ErrNotFound
	}
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "read existing import by hash")
	}
	return loadImportTx(ctx, tx, chatID, importID, false)
}

func loadImportTx(ctx context.Context, tx pgx.Tx, chatID int64, importID string, forUpdate bool) (rankingimport.Import, error) {
	query := `SELECT import_id,chat_id,created_by,created_at,month_start,source_hash,raw_text,status,applied_at
 FROM ranking_imports WHERE import_id=$1 AND chat_id=$2`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var imp rankingimport.Import
	var status string
	var monthDate time.Time
	err := tx.QueryRow(ctx, query, importID, chatID).Scan(
		&imp.ID, &imp.ChatID, &imp.CreatedBy, &imp.CreatedAt, &monthDate, &imp.Hash, &imp.RawText, &status, &imp.AppliedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return rankingimport.Import{}, rankingimport.ErrNotFound
	}
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "read import")
	}
	imp.Status = rankingimport.ImportStatus(status)
	imp.MonthStart = time.Date(monthDate.Year(), monthDate.Month(), 1, 0, 0, 0, 0, ranking.RankingLocation)

	entryQuery := `SELECT entry_id,line_number,imported_name,source_score_units,linked_user_id,status,COALESCE(parse_error,''),applied_at
 FROM ranking_import_entries WHERE import_id=$1 ORDER BY line_number`
	if forUpdate {
		entryQuery += ` FOR UPDATE`
	}
	rows, err := tx.Query(ctx, entryQuery, imp.ID)
	if err != nil {
		return rankingimport.Import{}, operationError(ctx, "read import entries")
	}
	defer rows.Close()
	for rows.Next() {
		var e rankingimport.Entry
		var entryStatus string
		if err := rows.Scan(&e.ID, &e.Line, &e.ImportedName, &e.Score, &e.LinkedUserID, &entryStatus, &e.Error, &e.AppliedAt); err != nil {
			return rankingimport.Import{}, operationError(ctx, "scan import entry")
		}
		e.Status = rankingimport.Status(entryStatus)
		imp.Entries = append(imp.Entries, e)
	}
	if rows.Err() != nil {
		return rankingimport.Import{}, operationError(ctx, "read import entries")
	}
	return imp, nil
}

func allValidApplied(entries []rankingimport.Entry) bool {
	hasValid := false
	for _, e := range entries {
		if e.Status == rankingimport.Invalid {
			continue
		}
		hasValid = true
		if e.AppliedAt == nil {
			return false
		}
	}
	return hasValid
}
