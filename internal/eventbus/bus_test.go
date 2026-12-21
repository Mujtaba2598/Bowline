package eventbus

import (
	"context"
	"path/filepath"
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

func TestEmitStoresEvent(t *testing.T) {
	ctx := context.Background()
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	bus := New(s, nil)
	ev := &v1.Event{Reason: "Test", Message: "hello", Kind: v1.KindWorkload, Name: "w"}
	bus.Emit(ctx, ev)
	if ev.ID == 0 {
		t.Fatal("expected event id assigned")
	}
	got, err := s.ListEvents(ctx, storage.EventFilter{Limit: 10})
	if err != nil || len(got) != 1 {
		t.Fatalf("events: %v %d", err, len(got))
	}
	if got[0].Reason != "Test" {
		t.Fatalf("reason mismatch: %s", got[0].Reason)
	}
	// defaults applied
	if got[0].Type != v1.EventNormal {
		t.Fatalf("default type not applied: %s", got[0].Type)
	}
	if got[0].Severity != v1.SeverityInfo {
		t.Fatalf("default severity not applied: %s", got[0].Severity)
	}
}
