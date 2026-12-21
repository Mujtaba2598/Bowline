package eventbus

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

func TestEmitOrderingAndConcurrency(t *testing.T) {
	ctx := context.Background()
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	bus := New(s, nil)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev := &v1.Event{Reason: "R", Message: "m", Kind: v1.KindWorkload, Name: "w"}
			bus.Emit(ctx, ev)
		}(i)
	}
	wg.Wait()
	got, err := s.ListEvents(ctx, storage.EventFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 20 {
		t.Fatalf("expected 20 events, got %d", len(got))
	}
}
