package controllers

import (
	"testing"
	"time"
)

func TestRestartBackoff(t *testing.T) {
	if restartBackoff(1) != 500*time.Millisecond {
		t.Fatal("first backoff wrong")
	}
	if restartBackoff(0) != 500*time.Millisecond {
		t.Fatal("zero attempt wrong")
	}
	// monotonic-ish growth capped at 30s
	prev := time.Duration(0)
	for i := int32(1); i <= 10; i++ {
		d := restartBackoff(i)
		if d > 30*time.Second {
			t.Fatalf("exceeded cap at %d: %v", i, d)
		}
		if d < prev {
			t.Fatalf("not non-decreasing at %d", i)
		}
		prev = d
	}
}
