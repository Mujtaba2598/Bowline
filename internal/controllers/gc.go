package controllers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

// GarbageCollectionReconciler removes orphaned and expired data.
type GarbageCollectionReconciler struct{}

func (g *GarbageCollectionReconciler) Name() string                { return "garbage-collection" }
func (g *GarbageCollectionReconciler) ResyncPeriod() time.Duration { return 15 * time.Second }
func (g *GarbageCollectionReconciler) WatchKinds() []string        { return nil }

func (g *GarbageCollectionReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	return []string{"gc"}, nil
}

func (g *GarbageCollectionReconciler) KeyFor(c v1.Change) (string, bool) { return "", false }

func (g *GarbageCollectionReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	now := rt.NowTime()
	eventRetention := rt.EventRetention
	if eventRetention <= 0 {
		eventRetention = 24 * time.Hour
	}
	sampleRetention := rt.SampleRetention
	if sampleRetention <= 0 {
		sampleRetention = 6 * time.Hour
	}
	changeLimit := rt.ChangeLogLimit
	if changeLimit <= 0 {
		changeLimit = 5000
	}
	maxLogLines := rt.MaxLogLines
	if maxLogLines <= 0 {
		maxLogLines = 2000
	}

	if _, err := rt.Store.PruneEvents(ctx, now.Add(-eventRetention)); err != nil {
		return fmt.Errorf("prune events: %w", err)
	}
	if _, err := rt.Store.PruneSamples(ctx, now.Add(-sampleRetention)); err != nil {
		return fmt.Errorf("prune samples: %w", err)
	}
	if _, err := rt.Store.PruneLogs(ctx, maxLogLines, now.Add(-5*time.Minute)); err != nil {
		return fmt.Errorf("prune logs: %w", err)
	}
	if _, err := rt.Store.PruneLogsBefore(ctx, now.Add(-eventRetention)); err != nil {
		return fmt.Errorf("prune old logs: %w", err)
	}
	rev, err := rt.Store.Revision(ctx)
	if err != nil {
		return err
	}
	if rev > changeLimit {
		if _, err := rt.Store.PruneChanges(ctx, rev-changeLimit); err != nil {
			return fmt.Errorf("prune changes: %w", err)
		}
	}

	// Delete allocations whose workload no longer exists.
	workloads, err := storage.Workloads.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	wlKeys := map[string]bool{}
	for _, w := range workloads {
		wlKeys[w.Metadata.Namespace+"/"+w.Metadata.Name] = true
	}
	allocs, err := storage.Allocations.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	allocKeys := map[string]bool{}
	for _, a := range allocs {
		allocKeys[a.Metadata.Namespace+"/"+a.Metadata.Name] = true
		if !wlKeys[a.Metadata.Namespace+"/"+a.Spec.Workload] {
			if _, err := storage.Allocations.Delete(ctx, rt.Store, a.Metadata.Namespace, a.Metadata.Name); err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
		}
	}

	// Delete scheduler decisions for missing allocations.
	decisions, err := storage.SchedulerDecisions.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	for _, d := range decisions {
		allocName := strings.TrimPrefix(d.Metadata.Name, "alloc-")
		if !allocKeys[d.Metadata.Namespace+"/"+allocName] {
			if _, err := storage.SchedulerDecisions.Delete(ctx, rt.Store, d.Metadata.Namespace, d.Metadata.Name); err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
		}
	}

	// Expire approvals past their deadline.
	approvals, err := storage.Approvals.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	for _, ap := range approvals {
		if ap.Status.State == v1.ApprovalPending && ap.Spec.ExpiresAt != nil && now.After(*ap.Spec.ExpiresAt) {
			ap.Status.State = v1.ApprovalExpired
			ap.Status.Result = "approval request expired before a decision was made"
			if err := storage.Approvals.Update(ctx, rt.Store, ap); err != nil && !errors.Is(err, storage.ErrConflict) {
				return err
			}
			rt.Emit(ctx, &v1.Event{
				Type: v1.EventWarning, Reason: "ApprovalExpired", Severity: v1.SeverityWarning, Source: "garbage-collection",
				Message: fmt.Sprintf("approval %s for %s on %s expired", ap.Metadata.Name, ap.Spec.Action, ap.Spec.TargetName),
				Kind:    v1.KindApproval, Namespace: ap.Metadata.Namespace, Name: ap.Metadata.Name,
			})
		}
	}
	return nil
}

// ClusterReconciler periodically recomputes cluster summary status.
type ClusterReconciler struct{}

func (c *ClusterReconciler) Name() string                { return "cluster" }
func (c *ClusterReconciler) ResyncPeriod() time.Duration { return 2 * time.Second }
func (c *ClusterReconciler) WatchKinds() []string        { return nil }
func (c *ClusterReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	return []string{"clusters"}, nil
}
func (c *ClusterReconciler) KeyFor(ch v1.Change) (string, bool) { return "", false }

func (c *ClusterReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	clusters, err := storage.Clusters.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	nodes, err := storage.Nodes.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	workloads, err := storage.Workloads.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	allocs, err := storage.Allocations.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	now := rt.NowTime()
	for _, cl := range clusters {
		st := v1.ClusterStatus{UpdatedAt: now}
		clusterNodes := map[string]bool{}
		for _, n := range nodes {
			clusterName := n.Spec.Cluster
			if clusterName == "" {
				clusterName = v1.DefaultCluster
			}
			if clusterName != cl.Metadata.Name {
				continue
			}
			clusterNodes[n.Metadata.Name] = true
			st.NodeCount++
			if n.Status.Phase == v1.NodeReady {
				st.ReadyNodes++
			}
			st.CPUCapacityMilli += n.Status.Capacity.CPU
			st.MemoryCapacity += n.Status.Capacity.Memory
		}
		for _, w := range workloads {
			wc := w.Spec.Cluster
			if wc == "" {
				wc = v1.DefaultCluster
			}
			if wc == cl.Metadata.Name {
				st.WorkloadCount++
			}
		}
		for _, a := range allocs {
			ac := a.Spec.Cluster
			if ac == "" {
				ac = v1.DefaultCluster
			}
			if ac != cl.Metadata.Name {
				continue
			}
			if a.Active() && clusterNodes[a.Spec.Node] {
				st.CPUScheduledMilli += a.Spec.Resources.Requests.CPU
				st.MemoryScheduled += a.Spec.Resources.Requests.Memory
			}
			if a.Status.Phase == v1.AllocRunning {
				st.RunningAllocations++
			}
		}
		switch {
		case st.NodeCount == 0:
			st.Health = "Unhealthy"
			st.Message = "no nodes are registered in this cluster"
		case st.ReadyNodes == st.NodeCount:
			st.Health = "Healthy"
			st.Message = fmt.Sprintf("all %d nodes are ready", st.NodeCount)
		case st.ReadyNodes > 0:
			st.Health = "Degraded"
			st.Message = fmt.Sprintf("%d of %d nodes are ready", st.ReadyNodes, st.NodeCount)
		default:
			st.Health = "Unhealthy"
			st.Message = fmt.Sprintf("0 of %d nodes are ready", st.NodeCount)
		}
		if st != cl.Status {
			cl.Status = st
			if err := storage.Clusters.Update(ctx, rt.Store, cl); err != nil {
				if errors.Is(err, storage.ErrConflict) {
					continue
				}
				return err
			}
		}
	}
	return nil
}
