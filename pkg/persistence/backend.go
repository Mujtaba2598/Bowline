// Package persistence provides backend-agnostic database primitives for
// Bowline. It supports SQLite (via modernc.org/sqlite, already a dependency)
// and PostgreSQL (via a driver that must be added to go.mod; see
// docs/POSTGRES_HA_PROPOSAL.md). It does not replace internal/storage.
package persistence

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// Backend is a database connection.
type Backend interface {
	Name() string
	Ping(ctx context.Context) error
	DB() *sql.DB
	Close() error
}

// SQLiteBackend wraps a modernc SQLite database.
type SQLiteBackend struct {
	db *sql.DB
}

// NewSQLite opens a SQLite database at path.
func NewSQLite(path string) (*SQLiteBackend, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLiteBackend{db: db}, nil
}

func (b *SQLiteBackend) Name() string { return "sqlite" }
func (b *SQLiteBackend) Ping(ctx context.Context) error {
	return b.db.PingContext(ctx)
}
func (b *SQLiteBackend) DB() *sql.DB  { return b.db }
func (b *SQLiteBackend) Close() error { return b.db.Close() }

// PostgresBackend wraps a PostgreSQL database.
type PostgresBackend struct {
	db *sql.DB
}

// NewPostgres opens a PostgreSQL database using the given driver name and DSN.
// The driver package must be imported by the caller (blank import) before
// calling this function; otherwise sql.Open fails with "unknown driver".
func NewPostgres(driver, dsn string) (*PostgresBackend, error) {
	if driver == "" {
		driver = "pgx"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("postgres ping: %w", err)
	}
	return &PostgresBackend{db: db}, nil
}

func (b *PostgresBackend) Name() string { return "postgres" }
func (b *PostgresBackend) Ping(ctx context.Context) error {
	return b.db.PingContext(ctx)
}
func (b *PostgresBackend) DB() *sql.DB  { return b.db }
func (b *PostgresBackend) Close() error { return b.db.Close() }
