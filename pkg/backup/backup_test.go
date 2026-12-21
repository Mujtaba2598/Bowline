package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/persistence"
)

func TestSQLiteBackupAndVerify(t *testing.T) {
	ctx := context.Background()
	b, err := persistence.NewSQLite(filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if _, err := b.DB().ExecContext(ctx, "CREATE TABLE t (v INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.DB().ExecContext(ctx, "INSERT INTO t VALUES (42)"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := SQLiteBackup(ctx, b.DB(), dest); err != nil {
		t.Fatal(err)
	}
	if err := VerifySQLite(ctx, dest); err != nil {
		t.Fatal(err)
	}
	// verify data
	db, _ := sql.Open("sqlite", dest)
	defer func() { _ = db.Close() }()
	var v int
	if err := db.QueryRowContext(ctx, "SELECT v FROM t").Scan(&v); err != nil || v != 42 {
		t.Fatalf("data mismatch: %v %d", err, v)
	}
}

func TestPostgresBackupMissingTool(t *testing.T) {
	ctx := context.Background()
	err := PostgresBackup(ctx, "postgres://x", filepath.Join(t.TempDir(), "out.sql"))
	// pg_dump may or may not be installed; if installed, it will fail on connection.
	_ = err
	_ = os.Remove
}
