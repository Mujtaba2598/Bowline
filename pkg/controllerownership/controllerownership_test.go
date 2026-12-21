package controllerownership

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/persistence"
)

func TestGuardLeadership(t *testing.T) {
	ctx := context.Background()
	b, err := persistence.NewSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	g := NewGuard(b.DB(), "ctrl", "node-a", 0)
	if err := g.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	ok, err := g.AcquireLeadership(ctx)
	if err != nil || !ok {
		t.Fatalf("acquire: %v %v", ok, err)
	}
	leader, err := g.IsLeader(ctx)
	if err != nil || !leader {
		t.Fatalf("isleader: %v %v", leader, err)
	}
	if err := g.CheckFencing(ctx, g.FencingToken()); err != nil {
		t.Fatal(err)
	}
	if err := g.CheckFencing(ctx, g.FencingToken()+1); err == nil {
		t.Fatal("expected stale token error")
	}
	if err := g.Release(ctx); err != nil {
		t.Fatal(err)
	}
}
