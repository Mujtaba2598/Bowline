// Package backup provides consistent backup and restore helpers for SQLite
// and PostgreSQL.
package backup

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"

	_ "modernc.org/sqlite"
)

// SQLiteBackup creates a consistent snapshot using VACUUM INTO.
func SQLiteBackup(ctx context.Context, db *sql.DB, destPath string) error {
	_, err := db.ExecContext(ctx, "VACUUM INTO ?", destPath)
	return err
}

// SQLiteRestore replaces destPath with srcPath (file copy). Caller must
// ensure no connections are open.
func SQLiteRestore(srcPath, destPath string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, data, 0o600)
}

// PostgresBackup runs pg_dump if available.
func PostgresBackup(ctx context.Context, dsn, destPath string) error {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		return fmt.Errorf("pg_dump not found: %w", err)
	}
	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	cmd := exec.CommandContext(ctx, "pg_dump", dsn, "-f", destPath)
	cmd.Stdout = f
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// VerifySQLite opens the backup and runs a simple query.
func VerifySQLite(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var n int
	return db.QueryRowContext(ctx, "SELECT 1").Scan(&n)
}
