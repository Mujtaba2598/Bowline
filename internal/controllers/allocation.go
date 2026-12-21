package controllers

import (
	"context"
	"errors"
	"fmt"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

// AllocationReconciler applies restart policies to failed allocations and
// returns them to the scheduling queue with exponential backoff.
type AllocationReconciler struct{}

func (a *AllocationReconciler) Name() string                { return "allocation" }
func (a *AllocationReconciler) ResyncPeriod() time.Duration { return time.Second }
func (a *AllocationReconciler) WatchKinds() []string {
	return []string{v1.KindAllocation, v1.KindWorkload}
}

func (a *AllocationReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	list, err := storage.Allocations.List(ctx, rt.Store, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(list))
	for _, al := range list {
		keys = append(keys, al.Metadata.Namespace+"/"+al.Metadata.Name)
	}
	return keys, nil
}

func (a *AllocationReconciler) KeyFor(c v1.Change) (string, bool) {
	if c.Kind != v1.KindAllocation {
		return "", false
	}
	ns := c.Namespace
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	return ns + "/" + c.Name, true
}

// restartBackoff returns the delay before restart attempt n (1-based).
func restartBackoff(attempt int32) time.Duration {
	base := 500 * time.Millisecond
	max := 30 * time.Second
	if attempt <= 1 {
		return base
	}
	d := base
	for i := int32(1); i < attempt && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	return d
}

func (a *AllocationReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	ns, name, ok := splitKey(key)
	if !ok {
		return nil
	}
	alloc, err := storage.Allocations.Get(ctx, rt.Store, ns, name)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	wl, err := storage.Workloads.Get(ctx, rt.Store, ns, alloc.Spec.Workload)
	if errors.Is(err, storage.ErrNotFound) {
		// Orphaned allocation: remove it so the agent stops its runtime.
		if _, derr := storage.Allocations.Delete(ctx, rt.Store, ns, name); derr != nil && !errors.Is(derr, storage.ErrNotFound) {
			return derr
		}
		return nil
	}
	if err != nil {
		return err
	}

	now := rt.NowTime()
	policy := alloc.Spec.RestartPolicy
	if policy == "" {
		policy = wl.Spec.RestartPolicy
	}

	var restart bool
	var backoffFrom time.Time
	var reason string
	switch alloc.Status.Phase {
	case v1.AllocFailed, v1.AllocLost:
		reason = alloc.Status.FailureReason
		if reason == "" {
			reason = "Unknown"
		}
		switch policy {
		case v1.RestartAlways:
			restart = true
		case v1.RestartOnFailure:
			restart = true
		default:
			restart = false
		}
		if alloc.Status.LastFailure != nil {
			backoffFrom = alloc.Status.LastFailure.OccurredAt
		} else if alloc.Status.FinishedAt != nil {
			backoffFrom = *alloc.Status.FinishedAt
		}
	case v1.AllocSucceeded:
		if policy != v1.RestartAlways {
			return nil
		}
		restart = true
		reason = "Completed"
		if alloc.Status.FinishedAt != nil {
			backoffFrom = *alloc.Status.FinishedAt
		}
	default:
		return nil
	}
	if !restart {
		return nil
	}
	if alloc.Spec.MaxRestarts > 0 && alloc.Spec.RestartCount >= alloc.Spec.MaxRestarts {
		return nil
	}

	nextAttempt := alloc.Spec.RestartCount + 1
	if !backoffFrom.IsZero() {
		readyAt := backoffFrom.Add(restartBackoff(nextAttempt))
		if now.Before(readyAt) {
			return &RequeueAfter{After: readyAt.Sub(now), Reason: "restart backoff"}
		}
	}

	// Re-enter the scheduling queue. Clearing spec.node removes the
	// allocation from the node's desired set so the agent stops the old
	// process/container.
	alloc.Spec.Node = ""
	alloc.Spec.RestartCount = nextAttempt
	alloc.Spec.ScheduledAt = nil
	alloc.Status.Phase = v1.AllocPending
	alloc.Status.Message = fmt.Sprintf("restarting after %s (attempt %d)", reason, nextAttempt)
	alloc.Status.PID = 0
	alloc.Status.ContainerID = ""
	alloc.Status.StartedAt = nil
	alloc.Status.FinishedAt = nil
	alloc.Status.ExitCode = nil
	alloc.Status.Health = ""
	alloc.Status.FailureReason = ""
	alloc.Status.Attempt = nextAttempt
	if err := storage.Allocations.Update(ctx, rt.Store, alloc); err != nil {
		if errors.Is(err, storage.ErrConflict) {
			return &RequeueAfter{After: 100 * time.Millisecond, Reason: "allocation conflict"}
		}
		return err
	}
	rt.Emit(ctx, &v1.Event{
		Type: v1.EventWarning, Reason: "AllocationRestarting", Severity: v1.SeverityWarning, Source: "allocation-controller",
		Message: fmt.Sprintf("allocation %s restarting after %s (attempt %d, restart policy %s)", alloc.Metadata.Name, reason, nextAttempt, policy),
		Kind:    v1.KindAllocation, Namespace: ns, Name: alloc.Metadata.Name,
		Labels: map[string]string{"workload": alloc.Spec.Workload},
	})
	return nil
}
