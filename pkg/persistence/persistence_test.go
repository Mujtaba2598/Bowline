package persistence

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSQLiteBackendPingAndClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	b, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if err := b.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.Name() != "sqlite" {
		t.Fatal("name mismatch")
	}
}

func TestPostgresBackendMissingDriver(t *testing.T) {
	_, err := NewPostgres("definitely-not-a-driver", "dsn")
	if err == nil {
		t.Fatal("expected error for missing driver")
	}
}
