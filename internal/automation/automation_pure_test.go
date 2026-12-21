package automation

import (
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func TestActionHashStable(t *testing.T) {
	if actionHash("a", "Workload", "ns", "n") != actionHash("a", "Workload", "ns", "n") {
		t.Fatal("not stable")
	}
	if actionHash("a", "Workload", "ns", "n") == actionHash("b", "Workload", "ns", "n") {
		t.Fatal("should differ")
	}
}

func TestParseClock(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
		mins int
	}{
		{"09:30", true, 570},
		{"23:59", true, 1439},
		{"24:00", false, 0},
		{"bad", false, 0},
		{"9:5", true, 545},
	}
	for _, c := range cases {
		m, ok := parseClock(c.in)
		if ok != c.ok || (ok && m != c.mins) {
			t.Errorf("parseClock(%q) = %d,%v want %d,%v", c.in, m, ok, c.mins, c.ok)
		}
	}
}

func TestContains(t *testing.T) {
	if !contains([]string{"a", "b"}, "b") {
		t.Fatal("expected true")
	}
	if contains([]string{"a"}, "z") {
		t.Fatal("expected false")
	}
}

func TestInMaintenanceNoWindows(t *testing.T) {
	p := &v1.AutomationPolicySpec{}
	if !inMaintenance(p, time.Now()) {
		t.Fatal("no windows should allow all")
	}
}

func TestInMaintenanceWindow(t *testing.T) {
	p := &v1.AutomationPolicySpec{
		MaintenanceWindows: []v1.MaintenanceWindow{{StartUTC: "09:00", EndUTC: "10:00"}},
	}
	// 09:30 UTC
	now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
	if !inMaintenance(p, now) {
		t.Fatal("expected in maintenance")
	}
	now = time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)
	if inMaintenance(p, now) {
		t.Fatal("expected not in maintenance")
	}
}
