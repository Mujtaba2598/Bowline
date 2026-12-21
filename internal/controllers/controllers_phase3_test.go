package controllers

import (
	"context"
	"path/filepath"
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"

	"github.com/Mujtaba2598/Bowline/internal/storage"
)

func TestNodeReconcilerKeysEmpty(t *testing.T) {
	ctx := context.Background()
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	rt := &Runtime{Store: s}
	nr := &NodeReconciler{}
	keys, err := nr.Keys(ctx, rt)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected no keys, got %d", len(keys))
	}
}

func TestNodeReconcilerReconcileMissingNode(t *testing.T) {
	ctx := context.Background()
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	rt := &Runtime{Store: s, NodeTimeout: 30 * 1000 * 1000 * 1000}
	nr := &NodeReconciler{}
	if err := nr.Reconcile(ctx, rt, "nope"); err != nil {
		t.Fatalf("expected nil for missing node, got %v", err)
	}
}

func TestKeyForAllocation(t *testing.T) {
	nr := &NodeReconciler{}
	key, ok := nr.KeyFor(v1.Change{Kind: v1.KindAllocation, Object: `{"spec":{"node":"node-a"}}`})
	if !ok || key != "node-a" {
		t.Fatalf("got %s %v", key, ok)
	}
	_, ok = nr.KeyFor(v1.Change{Kind: v1.KindAllocation, Object: `{}`})
	if ok {
		t.Fatal("expected false for missing node")
	}
}
