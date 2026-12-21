package observability

import "testing"

func TestRegistry(t *testing.T) {
	r := NewRegistry()
	c := r.Counter("sched_attempts")
	c.Inc()
	c.Inc()
	if c.Value() != 2 {
		t.Fatalf("counter %d", c.Value())
	}
	g := r.Gauge("sched_latency")
	g.Set(1.5)
	if g.Value() != 1.5 {
		t.Fatalf("gauge %v", g.Value())
	}
	// same instance
	if r.Counter("sched_attempts") != c {
		t.Fatal("expected same counter")
	}
}
