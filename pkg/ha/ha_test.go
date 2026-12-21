package ha

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/persistence"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	b, err := persistence.NewSQLite(filepath.Join(t.TempDir(), "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b.DB()
}

func TestLeaseAcquireAndRelease(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	m := NewManager(db, "leader", "node-a", 0)
	if err := m.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	ok, tok, err := m.Acquire(ctx)
	if err != nil || !ok {
		t.Fatalf("acquire: %v %v", ok, err)
	}
	if tok < 1 {
		t.Fatalf("bad fencing token %d", tok)
	}
	leader, err := m.IsLeader(ctx)
	if err != nil || !leader {
		t.Fatalf("isleader: %v %v", leader, err)
	}
	if err := m.Release(ctx); err != nil {
		t.Fatal(err)
	}
	leader, _ = m.IsLeader(ctx)
	if leader {
		t.Fatal("expected not leader after release")
	}
}

func TestLeaseContention(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	m1 := NewManager(db, "leader", "node-a", 0)
	m2 := NewManager(db, "leader", "node-b", 0)
	if err := m1.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	ok1, _, err := m1.Acquire(ctx)
	if err != nil || !ok1 {
		t.Fatalf("m1 acquire: %v %v", ok1, err)
	}
	ok2, _, err := m2.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ok2 {
		t.Fatal("m2 should not acquire while m1 holds lease")
	}
}
