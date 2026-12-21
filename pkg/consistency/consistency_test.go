package consistency

import (
	"errors"
	"testing"
)

func TestIdempotencyKeyStable(t *testing.T) {
	if IdempotencyKey("a", "b") != IdempotencyKey("a", "b") {
		t.Fatal("not stable")
	}
}

func TestRetryableStopsOnNonSerialization(t *testing.T) {
	err := Retryable(5, func() error { return errors.New("boom") })
	if err == nil || err.Error() != "boom" {
		t.Fatalf("got %v", err)
	}
}

func TestRetryableRetriesSerialization(t *testing.T) {
	n := 0
	err := Retryable(3, func() error {
		n++
		if n < 3 {
			return errors.New("serialization failure")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("expected 3 attempts, got %d", n)
	}
}
