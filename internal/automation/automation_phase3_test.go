package automation

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

func TestApproveMissingReturnsError(t *testing.T) {
	ctx := context.Background()
	s, err := storage.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	bus := eventbus.New(s, nil)
	eng := New(s, bus, nil, nil)
	if _, err := eng.Approve(ctx, "default", "nope", "alice", "reason"); err == nil {
		t.Fatal("expected error for missing approval")
	}
	if _, err := eng.Reject(ctx, "default", "nope", "alice", "reason"); err == nil {
		t.Fatal("expected error for missing approval")
	}
	_ = v1.ApprovalPending
}

func TestInMaintenanceDaysFilter(t *testing.T) {
	p := &v1.AutomationPolicySpec{
		MaintenanceWindows: []v1.MaintenanceWindow{{Days: []string{"Mon"}, StartUTC: "09:00", EndUTC: "10:00"}},
	}
	// Monday 09:30
	now := mustParse("2026-01-05T09:30:00Z")
	if !inMaintenance(p, now) {
		t.Fatal("expected in window")
	}
	// Tuesday 09:30 -> day not allowed
	now = mustParse("2026-01-06T09:30:00Z")
	if inMaintenance(p, now) {
		t.Fatal("expected not in window on wrong day")
	}
}

func mustParse(s string) time.Time {
	p, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return p
}
