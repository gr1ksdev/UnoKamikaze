// Package postgres implements durable V2 storage. It is never imported by the UNO engine.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
	"time"
)

var ErrConnection = errors.New("postgres: connection unavailable (check DATABASE_URL and database service)")

// Store owns its pool; callers must Close after all operations finish.
type Store struct{ pool *pgxpool.Pool }

// Open checks connectivity, but does not apply migrations. Errors deliberately
// omit driver messages, which may contain credentials or connection parameters.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, errors.New("postgres: DATABASE_URL is required")
	}
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("postgres: invalid DATABASE_URL")
	}
	// Explicit pool sizing instead of pgx defaults (max(4, NumCPU), no warm
	// connections): the database may be a long round trip away, so a couple
	// of connections stay warm to keep the first query of an action from
	// also paying TCP+TLS setup, while the ceiling stays modest because
	// game actions are in-memory and only lobby/results touch the database.
	// Values from DATABASE_URL (pool_max_conns etc.) still win when set;
	// pgx fills its own defaults otherwise, so presence in the DSN is the
	// only reliable signal that the operator chose a value.
	if !strings.Contains(databaseURL, "pool_max_conns") {
		cfg.MaxConns = 10
	}
	if !strings.Contains(databaseURL, "pool_min_conns") {
		cfg.MinConns = 2
	}
	if !strings.Contains(databaseURL, "pool_max_conn_lifetime") {
		cfg.MaxConnLifetime = 30 * time.Minute
	}
	if !strings.Contains(databaseURL, "pool_health_check_period") {
		cfg.HealthCheckPeriod = 30 * time.Second
	}
	if cfg.ConnConfig.ConnectTimeout <= 0 {
		cfg.ConnConfig.ConnectTimeout = 10 * time.Second
	}
	// No statement_timeout: migrations and ranking imports legitimately run
	// longer than any per-query cap that would help the hot path, and every
	// caller already bounds its context.
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, ErrConnection
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, ErrConnection
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

// operationError preserves cancellation without exposing SQL parameters/DSNs.
func operationError(ctx context.Context, operation string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("postgres: %s: %w", operation, err)
	}
	return fmt.Errorf("postgres: %s failed", operation)
}

// Rollback still runs when the operation context has expired, but cleanup itself
// must not hold a finalization task indefinitely on a broken connection.
func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
