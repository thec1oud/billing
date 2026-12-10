package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thec1oud/billing/internal/config"
)

func PostgresDSN(cfg *config.Config) string {
	databasePath := "/" + cfg.DBName
	databaseRawPath := "/" + url.PathEscape(cfg.DBName)
	sslMode := cfg.DBSSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	return (&url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DBUser, cfg.DBPassword),
		Host:     net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort)),
		Path:     databasePath,
		RawPath:  databaseRawPath,
		RawQuery: url.Values{"sslmode": {sslMode}}.Encode(),
	}).String()
}

func NewPostgresConnection(ctx context.Context, cfg *config.Config) (*pgx.Conn, error) {
	conn, err := pgx.Connect(ctx, PostgresDSN(cfg))
	if err != nil {
		return nil, fmt.Errorf("database connection failed: %w", err)
	}

	if err := conn.Ping(ctx); err != nil {
		return nil, fmt.Errorf("database ping failed: %w", errors.Join(err, conn.Close(context.Background())))
	}

	return conn, nil
}

// NewPostgresPool opens a pgxpool.Pool for repositories that compose multi-query
// transactions (e.g. the state machine engine), as opposed to the single
// long-lived *pgx.Conn used for migrations.
func NewPostgresPool(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, PostgresDSN(cfg))
	if err != nil {
		return nil, fmt.Errorf("database pool connection failed: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database pool ping failed: %w", err)
	}

	return pool, nil
}
