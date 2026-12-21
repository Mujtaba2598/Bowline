package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// SchedulerReconciler places pending allocations on nodes using the pure
// scheduling engine, persists an explanation for every attempt and emits
// scheduling events.
type SchedulerReconciler struct{}

func (s *SchedulerReconciler) Name() string                { return "scheduler" }
func (s *SchedulerReconciler) ResyncPeriod() time.Duration { return 500 * time.Millisecond }
func (s *SchedulerReconciler) WatchKinds() []string {
	return []string{v1.KindAllocation, v1.KindNode, v1.KindWorkload}
}

func (s *SchedulerReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	return []string{"scheduler"}, nil
}

func (s *SchedulerReconciler) KeyFor(c v1.Change) (string, bool) {
	switch c.Kind {
	case v1.KindNode, v1.KindWorkload:
		return "scheduler", true
	case v1.KindAllocation:
		if c.Object == "" {
			return "scheduler", true
		}
		var probe struct {
			Spec struct {
				Node string `json:"node"`
			} `json:"spec"`
			Status struct {
				Phase string `json:"phase"`
			} `json:"status"`
		}
		if err := json.Unmarshal([]byte(c.Object), &probe); err == nil {
			if probe.Status.Phase == v1.AllocPending && probe.Spec.Node == "" {
				return "scheduler", true
			}
		}
		return "", false
	}
	return "", false
}

func (s *SchedulerReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	allocList, err := storage.Allocations.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	var pending []*v1.Allocation
	for _, a := range allocList {
		if a.Status.Phase == v1.AllocPending && a.Spec.Node == "" {
			pending = append(pending, a)
		}
	}
	if rt.Metrics != nil {
		rt.Metrics.PendingAllocations.Set(float64(len(pending)))
	}
	if len(pending) == 0 {
		return nil
	}
	nodes, err := storage.Nodes.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	workloads, err := storage.Workloads.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	wlMap := map[string]*v1.Workload{}
	for _, w := range workloads {
		wlMap[w.Metadata.Namespace+"/"+w.Metadata.Name] = w
	}
	var predicted map[string]v1.ResourceList
	if rt.DemandProvider != nil {
		predicted = rt.DemandProvider(ctx)
	}
	// Higher priority allocations are placed first. Within one priority,
	// older allocations go first, then name order for determinism.
	sort.SliceStable(pending, func(i, j int) bool {
		pi, pj := int32(0), int32(0)
		if w := wlMap[pending[i].Metadata.Namespace+"/"+pending[i].Spec.Workload]; w != nil {
			pi = w.Spec.Priority
		}
		if w := wlMap[pending[j].Metadata.Namespace+"/"+pending[j].Spec.Workload]; w != nil {
			pj = w.Spec.Priority
		}
		if pi != pj {
			return pi > pj
		}
		if !pending[i].Metadata.CreatedAt.Equal(pending[j].Metadata.CreatedAt) {
			return pending[i].Metadata.CreatedAt.Before(pending[j].Metadata.CreatedAt)
		}
		return pending[i].Metadata.Name < pending[j].Metadata.Name
	})

	for _, alloc := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		wl := wlMap[alloc.Metadata.Namespace+"/"+alloc.Spec.Workload]
		if wl == nil {
			continue
		}
		res := scheduler.Schedule(scheduler.Input{
			Now:             rt.NowTime(),
			Nodes:           nodes,
			Allocations:     allocList,
			Workload:        wl,
			Allocation:      alloc,
			PredictedDemand: predicted,
		})
		now := rt.NowTime()
		if rt.Metrics != nil {
			result := "unscheduled"
			if res.Scheduled {
				result = "scheduled"
			}
			rt.Metrics.SchedulerAttempts.WithLabelValues(result, res.Strategy).Inc()
			rt.Metrics.SchedulerDuration.Observe(res.Duration.Seconds())
		}
		prevReason, hadDecision := s.saveDecision(ctx, rt, alloc, wl, res, now)
		if res.Scheduled {
			alloc.Spec.Node = res.Node
			alloc.Spec.ScheduledAt = &now
			alloc.Status.Phase = v1.AllocScheduled
			alloc.Status.Message = res.Reason
			if err := storage.Allocations.Update(ctx, rt.Store, alloc); err != nil {
				if errors.Is(err, storage.ErrConflict) {
					// Another controller changed the allocation; try again
					// on the next pass.
					continue
				}
				return err
			}
			// Make the placement visible to later decisions in this pass.
			for i := range allocList {
				if allocList[i].Metadata.Name == alloc.Metadata.Name && allocList[i].Metadata.Namespace == alloc.Metadata.Namespace {
					allocList[i] = alloc
				}
			}
			rt.Emit(ctx, &v1.Event{
				Type: v1.EventNormal, Reason: "Scheduled", Severity: v1.SeverityInfo, Source: "scheduler",
				Message: alloc.Metadata.Name + " scheduled: " + res.Reason,
				Kind:    v1.KindAllocation, Namespace: alloc.Metadata.Namespace, Name: alloc.Metadata.Name,
				Labels: map[string]string{"workload": alloc.Spec.Workload, "node": res.Node},
			})
		} else if !hadDecision || prevReason != res.Reason {
			rt.Emit(ctx, &v1.Event{
				Type: v1.EventWarning, Reason: "Unschedulable", Severity: v1.SeverityWarning, Source: "scheduler",
				Message: alloc.Metadata.Name + " cannot be scheduled: " + res.Reason,
				Kind:    v1.KindAllocation, Namespace: alloc.Metadata.Namespace, Name: alloc.Metadata.Name,
				Labels: map[string]string{"workload": alloc.Spec.Workload},
			})
		}
	}
	return nil
}

// saveDecision creates or updates the persisted explanation for an attempt.
// It returns the previous reason and whether a decision already existed.
func (s *SchedulerReconciler) saveDecision(ctx context.Context, rt *Runtime, alloc *v1.Allocation, wl *v1.Workload, res scheduler.Result, now time.Time) (string, bool) {
	name := "alloc-" + alloc.Metadata.Name
	ns := alloc.Metadata.Namespace
	spec := v1.SchedulerDecisionSpec{
		Allocation:   alloc.Metadata.Name,
		Workload:     alloc.Spec.Workload,
		Namespace:    ns,
		Replica:      alloc.Spec.Replica,
		Node:         res.Node,
		Scheduled:    res.Scheduled,
		Reason:       res.Reason,
		Strategy:     res.Strategy,
		Candidates:   res.Candidates,
		DurationUsec: res.Duration.Microseconds(),
	}
	prev, err := storage.SchedulerDecisions.Get(ctx, rt.Store, ns, name)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return "", false
	}
	if err == nil {
		prevReason := prev.Spec.Reason
		prev.Spec = spec
		if uerr := storage.SchedulerDecisions.Update(ctx, rt.Store, prev); uerr != nil && !errors.Is(uerr, storage.ErrConflict) {
			rt.Log.Warn("failed to update scheduler decision", "decision", name, "error", uerr)
		}
		return prevReason, true
	}
	dec := &v1.SchedulerDecision{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindSchedulerDecision},
		Metadata: v1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{"workload": alloc.Spec.Workload}},
		Spec:     spec,
	}
	if cerr := storage.SchedulerDecisions.Create(ctx, rt.Store, dec); cerr != nil && !errors.Is(cerr, storage.ErrAlreadyExists) {
		rt.Log.Warn("failed to create scheduler decision", "decision", name, "error", cerr)
	}
	_ = fmt.Sprintf("")
	_ = wl
	return "", false
}
