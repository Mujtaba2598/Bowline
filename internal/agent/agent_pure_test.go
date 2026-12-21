package agent

import (
	"testing"
)

func TestPercentOf(t *testing.T) {
	cases := []struct {
		part, total int64
		want        float64
	}{
		{0, 100, 0},
		{50, 100, 50},
		{100, 100, 100},
		{150, 100, 100},
		{-5, 100, 0},
		{5, 0, 0},
	}
	for _, c := range cases {
		got := percentOf(c.part, c.total)
		if got != c.want {
			t.Errorf("percentOf(%d,%d) = %v, want %v", c.part, c.total, got, c.want)
		}
	}
}

func TestRedactSecrets(t *testing.T) {
	got := redactSecrets("password=hunter2 and token=abc", []string{"hunter2", "abc"})
	if got != "password=[REDACTED] and token=[REDACTED]" {
		t.Fatalf("got %q", got)
	}
	// empty values ignored
	got = redactSecrets("keep", []string{""})
	if got != "keep" {
		t.Fatalf("got %q", got)
	}
}

func TestKeyOf(t *testing.T) {
	if keyOf("ns", "name") != "ns/name" {
		t.Fatal("keyOf wrong")
	}
}
