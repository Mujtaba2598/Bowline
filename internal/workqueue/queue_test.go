package workqueue

import (
	"context"
	"testing"
	"time"
)

func TestDeduplicateAndOrder(t *testing.T) {
	q := New(10*time.Millisecond, 100*time.Millisecond)
	q.Add("a")
	q.Add("b")
	q.Add("a")
	if q.Len() != 2 {
		t.Fatalf("expected 2 items, got %d", q.Len())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	k1, _ := q.Get(ctx)
	k2, _ := q.Get(ctx)
	if k1 != "a" || k2 != "b" {
		t.Fatalf("expected FIFO order a,b got %s,%s", k1, k2)
	}
}

func TestRateLimitedBackoff(t *testing.T) {
	q := New(20*time.Millisecond, 80*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	q.AddRateLimited("x") // ~20ms
	start := time.Now()
	key, _ := q.Get(ctx)
	if key != "x" {
		t.Fatalf("expected x, got %q", key)
	}
	if time.Since(start) < 10*time.Millisecond {
		t.Fatalf("first failure should back off")
	}
	q.AddRateLimited("x") // ~40ms
	start = time.Now()
	if _, _ = q.Get(ctx); time.Since(start) < 25*time.Millisecond {
		t.Fatalf("second backoff was too short")
	}
	q.AddRateLimited("x") // ~80ms (capped)
	q.AddRateLimited("x") // stays 80ms
	start = time.Now()
	if _, _ = q.Get(ctx); time.Since(start) < 50*time.Millisecond {
		t.Fatalf("backoff did not grow to the cap")
	}
	q.Forget("x")
	q.AddRateLimited("x") // reset to ~20ms
	start = time.Now()
	if _, _ = q.Get(ctx); time.Since(start) > 60*time.Millisecond {
		t.Fatalf("Forget did not reset backoff")
	}
}

func TestAddAfterAndShutdown(t *testing.T) {
	q := New(10*time.Millisecond, 50*time.Millisecond)
	q.AddAfter("later", 60*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	key, _ := q.Get(ctx)
	if key != "later" || time.Since(start) < 50*time.Millisecond {
		t.Fatalf("AddAfter fired too early: %q after %v", key, time.Since(start))
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		q.ShutDown()
	}()
	_, shutdown := q.Get(ctx)
	if !shutdown {
		t.Fatalf("expected shutdown")
	}
}
