// Package database owns the PostgreSQL connection pool shared by the API.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrInvalidDatabaseURL is returned when the connection string cannot be
// parsed. It deliberately carries no detail from the connection string.
var ErrInvalidDatabaseURL = errors.New("database: DATABASE_URL is not a valid PostgreSQL connection string")

// pingTimeout bounds the startup connectivity check so a misconfigured
// database fails fast instead of hanging the process.
const pingTimeout = 5 * time.Second

// NewPool parses databaseURL, opens a pgx connection pool, and verifies that
// the database is reachable. Callers must Close the returned pool.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// pgx only redacts passwords in parse errors on a best-effort basis, and
		// this error reaches the logs. Return a static message so the
		// connection string can never leak.
		return nil, ErrInvalidDatabaseURL
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: create pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: ping: %w", err)
	}

	return pool, nil
}
