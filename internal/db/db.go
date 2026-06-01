// Package db handles PostgreSQL connectivity via pgx/v5.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/config"
)

// Pool wraps pgxpool.Pool for easy injection.
type Pool = pgxpool.Pool

// Connect creates and validates a connection pool using the supplied config.
func Connect(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("parse db config: %w", err)
	}

	poolCfg.MaxConns = int32(cfg.MaxOpenConns)
	poolCfg.MinConns = int32(cfg.MaxIdleConns)
	poolCfg.HealthCheckPeriod = 30 * time.Second
	poolCfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	// Ping with a tight timeout so startup fails fast on misconfiguration.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	log.Info().
		Str("host", cfg.Host).
		Int("port", cfg.Port).
		Str("db", cfg.Name).
		Msg("database connected")

	return pool, nil
}

// MustConnect is like Connect but panics on error. Useful in main() startup.
func MustConnect(ctx context.Context, cfg config.DatabaseConfig) *pgxpool.Pool {
	pool, err := Connect(ctx, cfg)
	if err != nil {
		panic(fmt.Sprintf("database connection failed: %v", err))
	}
	return pool
}
