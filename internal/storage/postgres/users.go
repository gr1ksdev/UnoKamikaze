package postgres

import (
	"context"
	"errors"

	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func observeGroupUser(ctx context.Context, db executor, u groups.KnownUser) error {
	if u.ChatID == 0 || u.UserID <= 0 || u.LastSeenAt.IsZero() {
		return groups.ErrInvalid
	}
	var username any
	if u.Username != "" {
		username = u.Username
	}
	_, err := db.Exec(ctx, `INSERT INTO known_group_users(chat_id,user_id,display_name,username,last_seen_at) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(chat_id,user_id) DO UPDATE SET display_name=EXCLUDED.display_name,username=EXCLUDED.username,last_seen_at=EXCLUDED.last_seen_at
 WHERE EXCLUDED.last_seen_at>=known_group_users.last_seen_at`, u.ChatID, u.UserID, u.DisplayName, username, u.LastSeenAt)
	return err
}
func (s *Store) ObserveGroupUser(ctx context.Context, u groups.KnownUser) error {
	if err := observeGroupUser(ctx, s.pool, u); err != nil {
		return operationError(ctx, "observe group user")
	}
	return nil
}
func (s *Store) KnownGroupUsers(ctx context.Context, chatID int64) ([]groups.KnownUser, error) {
	rows, err := s.pool.Query(ctx, `SELECT chat_id,user_id,display_name,COALESCE(username,''),last_seen_at FROM known_group_users WHERE chat_id=$1 ORDER BY user_id`, chatID)
	if err != nil {
		return nil, operationError(ctx, "list known users")
	}
	defer rows.Close()
	var users []groups.KnownUser
	for rows.Next() {
		var u groups.KnownUser
		if err = rows.Scan(&u.ChatID, &u.UserID, &u.DisplayName, &u.Username, &u.LastSeenAt); err != nil {
			return nil, operationError(ctx, "read known user")
		}
		users = append(users, u)
	}
	if rows.Err() != nil {
		return nil, operationError(ctx, "list known users")
	}
	return users, nil
}

// UserLanguage returns the language the user picked with the Language
// button in the private /start. ok=false means no saved choice: the
// caller detects from the Telegram language_code instead.
func (s *Store) UserLanguage(ctx context.Context, userID int64) (string, bool, error) {
	var language string
	err := s.pool.QueryRow(ctx, `SELECT language FROM user_preferences WHERE user_id=$1`, userID).Scan(&language)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, operationError(ctx, "read user language")
	}
	return language, true, nil
}

// SetUserLanguage saves the language picked in the private /start.
func (s *Store) SetUserLanguage(ctx context.Context, userID int64, language string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO user_preferences(user_id,language) VALUES($1,$2)
 ON CONFLICT(user_id) DO UPDATE SET language=EXCLUDED.language,updated_at=now()`, userID, language)
	if err != nil {
		return operationError(ctx, "save user language")
	}
	return nil
}

// ClearUserLanguage removes the manual pick, returning the user to
// automatic detection from the Telegram language_code.
func (s *Store) ClearUserLanguage(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_preferences WHERE user_id=$1`, userID)
	if err != nil {
		return operationError(ctx, "clear user language")
	}
	return nil
}
