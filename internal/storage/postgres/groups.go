package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/jackc/pgx/v5"
)

const groupColumns = `chat_id,ranking_system,swap_hands,installed_by_user_id,config_revision,created_at,updated_at`

type scanner interface{ Scan(...any) error }

func scanGroup(row scanner) (groups.Config, error) {
	var c groups.Config
	err := row.Scan(&c.ChatID, &c.RankingSystem, &c.SwapHands, &c.InstalledByUserID, &c.Revision, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

var (
	_ groups.Repository        = (*Store)(nil)
	_ groups.GlobalRepository  = (*Store)(nil)
	_ groups.CleanupRepository = (*Store)(nil)
)

// The no-op conflict update also returns the row under concurrent creation.
func (s *Store) GetOrCreateGroupConfig(ctx context.Context, chatID int64) (groups.Config, error) {
	if chatID == 0 {
		return groups.Config{}, groups.ErrInvalid
	}
	c, err := scanGroup(s.pool.QueryRow(ctx, `INSERT INTO group_configs(chat_id) VALUES($1)
 ON CONFLICT(chat_id) DO UPDATE SET chat_id=EXCLUDED.chat_id RETURNING `+groupColumns, chatID))
	if err != nil {
		return groups.Config{}, operationError(ctx, "get group configuration")
	}
	return c, nil
}
func (s *Store) SetRankingSystem(ctx context.Context, chatID int64, system groups.RankingSystem) (groups.Config, error) {
	if chatID == 0 || !system.Valid() {
		return groups.Config{}, groups.ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return groups.Config{}, operationError(ctx, "begin set ranking system")
	}
	defer rollback(tx)

	// Ensure group config exists and lock it.
	var currentSystem string
	err = tx.QueryRow(ctx, `INSERT INTO group_configs(chat_id) VALUES($1)
 ON CONFLICT(chat_id) DO UPDATE SET chat_id=EXCLUDED.chat_id RETURNING ranking_system`, chatID).Scan(&currentSystem)
	if err != nil {
		return groups.Config{}, operationError(ctx, "lock group config")
	}

	if currentSystem == string(system) {
		var c groups.Config
		c, err = scanGroup(tx.QueryRow(ctx, `SELECT `+groupColumns+` FROM group_configs WHERE chat_id=$1`, chatID))
		if err != nil {
			return groups.Config{}, operationError(ctx, "read current group config")
		}
		_ = tx.Commit(ctx)
		return c, nil
	}

	// Forbid changing ranking system if existing scores/stats would be incompatible.
	var hasConflict bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM player_group_stats WHERE chat_id=$1 AND ranking_system <> $2
		UNION ALL
		SELECT 1 FROM completed_games WHERE chat_id=$1 AND scoring_status='scored' AND ranking_system <> $2
	)`, chatID, string(system)).Scan(&hasConflict)
	if err != nil {
		return groups.Config{}, operationError(ctx, "check ranking system compatibility")
	}
	if hasConflict {
		return groups.Config{}, groups.ErrNeedsProductDecision
	}

	c, err := scanGroup(tx.QueryRow(ctx, `UPDATE group_configs SET
 ranking_system=$2,
 config_revision=config_revision+1,
 updated_at=now()
 WHERE chat_id=$1 RETURNING `+groupColumns, chatID, string(system)))
	if err != nil {
		return groups.Config{}, operationError(ctx, "update ranking system")
	}

	if err = tx.Commit(ctx); err != nil {
		return groups.Config{}, operationError(ctx, "commit set ranking system")
	}
	return c, nil
}

func (s *Store) SetSwapHands(ctx context.Context, chatID int64, setting groups.SwapHandsSetting) (groups.Config, error) {
	if chatID == 0 || !setting.Valid() {
		return groups.Config{}, groups.ErrInvalid
	}
	c, err := scanGroup(s.pool.QueryRow(ctx, `INSERT INTO group_configs(chat_id,swap_hands) VALUES($1,$2)
 ON CONFLICT(chat_id) DO UPDATE SET
 swap_hands=EXCLUDED.swap_hands,
 config_revision=group_configs.config_revision + CASE WHEN group_configs.swap_hands <> EXCLUDED.swap_hands THEN 1 ELSE 0 END,
 updated_at=now()
 RETURNING `+groupColumns, chatID, string(setting)))
	if err != nil {
		return groups.Config{}, operationError(ctx, "set swap hands setting")
	}
	return c, nil
}

// GetGlobalSwapHands returns the bot-wide hand-swap default. A missing row
// (should not happen after migration 0018) means the original default: on.
func (s *Store) GetGlobalSwapHands(ctx context.Context) (bool, error) {
	var enabled bool
	err := s.pool.QueryRow(ctx, `SELECT swap_hands_enabled FROM global_settings WHERE id=true`).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return true, operationError(ctx, "get global swap hands setting")
	}
	return enabled, nil
}

func (s *Store) SetGlobalSwapHands(ctx context.Context, enabled bool) (bool, error) {
	var stored bool
	err := s.pool.QueryRow(ctx, `INSERT INTO global_settings(id,swap_hands_enabled) VALUES(true,$1)
 ON CONFLICT(id) DO UPDATE SET swap_hands_enabled=EXCLUDED.swap_hands_enabled, updated_at=now()
 RETURNING swap_hands_enabled`, enabled).Scan(&stored)
	if err != nil {
		return enabled, operationError(ctx, "set global swap hands setting")
	}
	return stored, nil
}

func (s *Store) SetInstalledBy(ctx context.Context, chatID int64, installerID int64) (groups.Config, error) {
	if chatID == 0 || installerID <= 0 {
		return groups.Config{}, groups.ErrInvalid
	}
	c, err := scanGroup(s.pool.QueryRow(ctx, `INSERT INTO group_configs(chat_id,installed_by_user_id,installed_at) VALUES($1,$2,now())
 ON CONFLICT(chat_id) DO UPDATE SET installed_by_user_id=EXCLUDED.installed_by_user_id,
 installed_at=now(),
 updated_at=now() RETURNING `+groupColumns, chatID, installerID))
	if err != nil {
		return groups.Config{}, operationError(ctx, "set installed by user")
	}
	return c, nil
}

func (s *Store) ObserveGroupTitle(ctx context.Context, chatID int64, title string) error {
	title = strings.TrimSpace(title)
	if chatID == 0 || title == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO group_configs(chat_id, title) VALUES($1, $2)
 ON CONFLICT(chat_id) DO UPDATE SET title=EXCLUDED.title, updated_at=now()
 WHERE EXCLUDED.title <> '' AND group_configs.title IS DISTINCT FROM EXCLUDED.title`, chatID, title)
	if err != nil {
		return operationError(ctx, "observe group title")
	}
	return nil
}
