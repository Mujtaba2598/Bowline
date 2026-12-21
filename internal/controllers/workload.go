package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

// splitKey splits a "namespace/name" work queue key.
func splitKey(key string) (ns, name string, ok bool) {
	ns, name, ok = strings.Cut(key, "/")
	if !ok || ns == "" || name == "" {
		return "", "", false
	}
	return ns, name, true
}

// allocationName returns the stable allocation name for a workload slot. The
// workload part is truncated so that "bowline-" + name fits in 63 characters
// for the Docker runtime.
func allocationName(workload string, slot int32) string {
	base := workload
	const maxBase = 48
	if len(base) > maxBase {
		base = strings.TrimRight(base[:maxBase], "-")
	}
	return fmt.Sprintf("%s-%d", base, slot)
}

// WorkloadReconciler keeps the allocations of each workload equal to its
// desired replica count and computes workload status.
type WorkloadReconciler struct{}

func (w *WorkloadReconciler) Name() string                { return "workload" }
func (w *WorkloadReconciler) ResyncPeriod() time.Duration { return 2 * time.Second }
func (w *WorkloadReconciler) WatchKinds() []string {
	return []string{v1.KindWorkload, v1.KindAllocation}
}

func (w *WorkloadReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	list, err := storage.Workloads.List(ctx, rt.Store, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(list))
	for _, wl := range list {
		keys = append(keys, wl.Metadata.Namespace+"/"+wl.Metadata.Name)
	}
	return keys, nil
}

func (w *WorkloadReconciler) KeyFor(c v1.Change) (string, bool) {
	ns := c.Namespace
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	if c.Kind == v1.KindWorkload {
		return ns + "/" + c.Name, true
	}
	if c.Kind == v1.KindAllocation && c.Object != "" {
		var probe struct {
			Spec struct {
				Workload string `json:"workload"`
			} `json:"spec"`
		}
		if err := json.Unmarshal([]byte(c.Object), &probe); err != nil || probe.Spec.Workload == "" {
			return "", false
		}
		return ns + "/" + probe.Spec.Workload, true
	}
	return "", false
}

func (w *WorkloadReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	ns, name, ok := splitKey(key)
	if !ok {
		return nil
	}
	wl, err := storage.Workloads.Get(ctx, rt.Store, ns, name)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	allocs, err := storage.Allocations.List(ctx, rt.Store, ns)
	if err != nil {
		return err
	}
	bySlot := map[int32][]*v1.Allocation{}
	for _, a := range allocs {
		if a.Spec.Workload != name {
			continue
		}
		bySlot[a.Spec.Replica] = append(bySlot[a.Spec.Replica], a)
	}

	now := rt.NowTime()
	desired := int(wl.Spec.Replicas)
	// Remove allocations beyond the desired replica count.
	for slot, list := range bySlot {
		if int(slot) < desired && len(list) == 1 {
			continue
		}
		for _, a := range list {
			if int(slot) < desired {
				// Duplicate allocation for an active slot; keep the best one.
				best := pickBest(list)
				if a.Metadata.Name == best.Metadata.Name {
					continue
				}
			}
			if _, err := storage.Allocations.Delete(ctx, rt.Store, ns, a.Metadata.Name); err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
			reason := "ScaledDown"
			if int(slot) < desired {
				reason = "DuplicateRemoved"
			}
			rt.Emit(ctx, &v1.Event{
				Type: v1.EventNormal, Reason: reason, Severity: v1.SeverityInfo, Source: "workload-controller",
				Message: fmt.Sprintf("allocation %s removed (%s)", a.Metadata.Name, strings.ToLower(reason)),
				Kind:    v1.KindWorkload, Namespace: ns, Name: name,
			})
		}
	}

	// Create or replace allocations for every desired slot.
	for slot := 0; slot < desired; slot++ {
		slot32 := int32(slot)
		wantName := allocationName(name, slot32)
		wantSpec := allocationSpecFor(wl, slot32)
		var existing *v1.Allocation
		for _, a := range bySlot[slot32] {
			if a.Metadata.Name == wantName && existing == nil {
				existing = a
				continue
			}
			// Another allocation occupies this slot under a different name.
			if _, err := storage.Allocations.Delete(ctx, rt.Store, ns, a.Metadata.Name); err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
		}
		if existing != nil {
			if !allocationSpecEqual(existing.Spec, wantSpec) {
				// Configuration changed: replace the allocation (recreate).
				if _, err := storage.Allocations.Delete(ctx, rt.Store, ns, existing.Metadata.Name); err != nil && !errors.Is(err, storage.ErrNotFound) {
					return err
				}
				rt.Emit(ctx, &v1.Event{
					Type: v1.EventNormal, Reason: "AllocationReplaced", Severity: v1.SeverityInfo, Source: "workload-controller",
					Message: fmt.Sprintf("allocation %s replaced because the workload spec changed", wantName),
					Kind:    v1.KindWorkload, Namespace: ns, Name: name,
				})
				existing = nil
			}
		}
		if existing != nil {
			continue
		}
		a := &v1.Allocation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAllocation},
			Metadata: v1.ObjectMeta{
				Name:      wantName,
				Namespace: ns,
				Labels:    copyLabels(wl.Metadata.Labels),
				Annotations: map[string]string{
					"bowline.io/workloadGeneration": fmt.Sprintf("%d", wl.Metadata.Generation),
				},
			},
			Spec: wantSpec,
		}
		a.Status.Phase = v1.AllocPending
		a.Status.Message = "waiting to be scheduled"
		if err := storage.Allocations.Create(ctx, rt.Store, a); err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				continue
			}
			return err
		}
		rt.Emit(ctx, &v1.Event{
			Type: v1.EventNormal, Reason: "AllocationCreated", Severity: v1.SeverityInfo, Source: "workload-controller",
			Message: fmt.Sprintf("allocation %s created for replica %d", a.Metadata.Name, slot32),
			Kind:    v1.KindAllocation, Namespace: ns, Name: a.Metadata.Name,
			Labels: map[string]string{"workload": name},
		})
	}

	// Recompute workload status from the current allocations.
	allocs, err = storage.Allocations.List(ctx, rt.Store, ns)
	if err != nil {
		return err
	}
	status := computeWorkloadStatus(wl, allocs, now)
	if !reflect.DeepEqual(status, wl.Status) {
		oldPhase := wl.Status.Phase
		wl.Status = status
		if err := storage.Workloads.Update(ctx, rt.Store, wl); err != nil {
			if errors.Is(err, storage.ErrConflict) {
				return &RequeueAfter{After: 100 * time.Millisecond, Reason: "workload status conflict"}
			}
			return err
		}
		if oldPhase != status.Phase && status.Phase != "" {
			evType := v1.EventNormal
			sev := v1.SeverityInfo
			if status.Phase == v1.WorkloadDegraded || status.Phase == v1.WorkloadFailed {
				evType = v1.EventWarning
				sev = v1.SeverityWarning
			}
			rt.Emit(ctx, &v1.Event{
				Type: evType, Reason: "WorkloadPhaseChanged", Severity: sev, Source: "workload-controller",
				Message: fmt.Sprintf("workload phase changed from %s to %s: %s", oldPhase, status.Phase, status.Message),
				Kind:    v1.KindWorkload, Namespace: ns, Name: name,
			})
		}
	}
	return nil
}

func pickBest(list []*v1.Allocation) *v1.Allocation {
	rank := func(phase string) int {
		switch phase {
		case v1.AllocRunning:
			return 5
		case v1.AllocStarting:
			return 4
		case v1.AllocScheduled:
			return 3
		case v1.AllocPending:
			return 2
		case v1.AllocFailed, v1.AllocLost:
			return 1
		}
		return 0
	}
	best := list[0]
	for _, a := range list[1:] {
		if rank(a.Status.Phase) > rank(best.Status.Phase) {
			best = a
		}
	}
	return best
}

func copyLabels(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copySecretEnv(in map[string]v1.SecretKeyRef) map[string]v1.SecretKeyRef {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]v1.SecretKeyRef, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func secretEnvEqual(a, b map[string]v1.SecretKeyRef) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || vb != va {
			return false
		}
	}
	return true
}

func allocationSpecFor(wl *v1.Workload, slot int32) v1.AllocationSpec {
	return v1.AllocationSpec{
		Workload:      wl.Metadata.Name,
		Replica:       slot,
		Runtime:       wl.Spec.Runtime,
		Image:         wl.Spec.Image,
		Command:       append([]string(nil), wl.Spec.Command...),
		Args:          append([]string(nil), wl.Spec.Args...),
		Env:           copyLabels(wl.Spec.Env),
		SecretEnv:     copySecretEnv(wl.Spec.SecretEnv),
		Resources:     wl.Spec.Resources,
		RestartPolicy: wl.Spec.RestartPolicy,
		HealthCheck:   wl.Spec.HealthCheck,
		Priority:      wl.Spec.Priority,
		Cluster:       wl.Spec.Cluster,
	}
}

// allocationSpecEqual compares the fields that are copied from the workload.
func allocationSpecEqual(a, b v1.AllocationSpec) bool {
	return a.Runtime == b.Runtime &&
		a.Image == b.Image &&
		stringSlicesEqual(a.Command, b.Command) &&
		stringSlicesEqual(a.Args, b.Args) &&
		mapsEqual(a.Env, b.Env) &&
		secretEnvEqual(a.SecretEnv, b.SecretEnv) &&
		a.Resources == b.Resources &&
		a.RestartPolicy == b.RestartPolicy &&
		a.Priority == b.Priority &&
		healthEqual(a.HealthCheck, b.HealthCheck)
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func healthEqual(a, b *v1.HealthCheck) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func computeWorkloadStatus(wl *v1.Workload, allAllocs []*v1.Allocation, now time.Time) v1.WorkloadStatus {
	desired := wl.Spec.Replicas
	var running, ready, pending, failed, restarts int32
	for _, a := range allAllocs {
		if a.Spec.Workload != wl.Metadata.Name || a.Spec.Replica >= desired {
			continue
		}
		restarts += a.Spec.RestartCount
		switch a.Status.Phase {
		case v1.AllocRunning:
			running++
			if a.Status.Health != "Unhealthy" {
				ready++
			}
		case v1.AllocPending, v1.AllocScheduled, v1.AllocStarting:
			pending++
		case v1.AllocFailed, v1.AllocLost:
			failed++
		}
	}
	st := v1.WorkloadStatus{
		ObservedGeneration: wl.Metadata.Generation,
		Replicas:           desired,
		ReadyReplicas:      ready,
		RunningReplicas:    running,
		PendingReplicas:    pending,
		FailedReplicas:     failed,
		RestartsTotal:      restarts,
		LastTransitionAt:   wl.Status.LastTransitionAt,
	}
	switch {
	case desired == 0:
		st.Phase = v1.WorkloadPending
		st.Message = "workload is scaled to zero"
	case running == desired && failed == 0 && pending == 0:
		st.Phase = v1.WorkloadRunning
		st.Message = fmt.Sprintf("all %d replicas are running", desired)
	case running > 0:
		st.Phase = v1.WorkloadDegraded
		st.Message = fmt.Sprintf("%d of %d replicas running, %d pending, %d failed", running, desired, pending, failed)
	case pending > 0:
		st.Phase = v1.WorkloadPending
		st.Message = fmt.Sprintf("waiting for replicas: %d pending, %d failed of %d", pending, failed, desired)
	default:
		st.Phase = v1.WorkloadFailed
		st.Message = fmt.Sprintf("no replicas are running: %d failed of %d", failed, desired)
	}
	if st.Phase != wl.Status.Phase || wl.Status.LastTransitionAt.IsZero() {
		st.LastTransitionAt = now
	}
	avail := "False"
	availReason := "ReplicasUnavailable"
	availMsg := st.Message
	if desired == 0 {
		avail = "True"
		availReason = "ScaledToZero"
	} else if ready == desired {
		avail = "True"
		availReason = "MinimumReplicasAvailable"
	}
	st.Conditions = []v1.Condition{
		{Type: "Available", Status: avail, Reason: availReason, Message: availMsg, LastTransitionTime: transitionTime(wl.Status.Conditions, "Available", avail, st.LastTransitionAt)},
	}
	prog := "True"
	progReason := "Reconciled"
	if pending > 0 && running == 0 {
		progReason = "Scheduling"
	} else if pending > 0 {
		progReason = "RolloutInProgress"
	} else if failed > 0 && ready < desired {
		progReason = "Recovering"
	} else if ready == desired {
		prog = "False"
		progReason = "Complete"
	}
	st.Conditions = append(st.Conditions, v1.Condition{Type: "Progressing", Status: prog, Reason: progReason, Message: st.Message, LastTransitionTime: transitionTime(wl.Status.Conditions, "Progressing", prog, st.LastTransitionAt)})
	return st
}

func transitionTime(conds []v1.Condition, typ, status string, fallback time.Time) time.Time {
	for _, c := range conds {
		if c.Type == typ && c.Status == status && !c.LastTransitionTime.IsZero() {
			return c.LastTransitionTime
		}
	}
	return fallback
}
