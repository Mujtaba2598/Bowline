package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

// NodeReconciler watches node heartbeats, sets node health and allocated
// resources, and declares allocations Lost when a node stops reporting.
type NodeReconciler struct{}

func (n *NodeReconciler) Name() string                { return "node-health" }
func (n *NodeReconciler) ResyncPeriod() time.Duration { return time.Second }
func (n *NodeReconciler) WatchKinds() []string {
	return []string{v1.KindNode, v1.KindAllocation}
}

func (n *NodeReconciler) Keys(ctx context.Context, rt *Runtime) ([]string, error) {
	list, err := storage.Nodes.List(ctx, rt.Store, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(list))
	for _, node := range list {
		keys = append(keys, node.Metadata.Name)
	}
	return keys, nil
}

func (n *NodeReconciler) KeyFor(c v1.Change) (string, bool) {
	switch c.Kind {
	case v1.KindNode:
		return c.Name, true
	case v1.KindAllocation:
		if c.Object == "" {
			return "", false
		}
		var probe struct {
			Spec struct {
				Node string `json:"node"`
			} `json:"spec"`
		}
		if err := json.Unmarshal([]byte(c.Object), &probe); err != nil || probe.Spec.Node == "" {
			return "", false
		}
		return probe.Spec.Node, true
	}
	return "", false
}

func (n *NodeReconciler) Reconcile(ctx context.Context, rt *Runtime, key string) error {
	node, err := storage.Nodes.Get(ctx, rt.Store, "", key)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := rt.NowTime()
	timeout := rt.NodeTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	allocs, err := storage.Allocations.List(ctx, rt.Store, "")
	if err != nil {
		return err
	}
	var allocated v1.ResourceList
	var count int
	var nodeAllocs []*v1.Allocation
	for _, a := range allocs {
		if a.Spec.Node != node.Metadata.Name {
			continue
		}
		if a.Active() {
			allocated = allocated.Add(a.Spec.Resources.Requests)
			count++
		}
		if a.Status.Phase == v1.AllocScheduled || a.Status.Phase == v1.AllocStarting || a.Status.Phase == v1.AllocRunning {
			nodeAllocs = append(nodeAllocs, a)
		}
	}

	lastBeat := node.Status.HeartbeatAt
	if lastBeat.IsZero() {
		lastBeat = node.Status.RegisteredAt
	}
	fresh := !lastBeat.IsZero() && now.Sub(lastBeat) <= timeout

	changed := false
	oldPhase := node.Status.Phase
	if node.Status.Allocated != allocated || node.Status.AllocCount != count {
		node.Status.Allocated = allocated
		node.Status.AllocCount = count
		changed = true
	}

	if fresh {
		if node.Status.Phase != v1.NodeReady {
			node.Status.Phase = v1.NodeReady
			node.Status.Message = "agent heartbeat is current"
			changed = true
		}
		if setNodeCondition(node, "Ready", "True", "HeartbeatOK", "agent is reporting heartbeats", now) {
			changed = true
		}
	} else {
		age := now.Sub(lastBeat).Round(time.Second)
		msg := fmt.Sprintf("no heartbeat from agent for %s (timeout %s)", age, timeout)
		if node.Status.Phase != v1.NodeNotReady {
			node.Status.Phase = v1.NodeNotReady
			node.Status.Message = msg
			changed = true
		}
		if setNodeCondition(node, "Ready", "False", "HeartbeatTimeout", msg, now) {
			changed = true
		}
	}
	if changed {
		if err := storage.Nodes.Update(ctx, rt.Store, node); err != nil {
			if errors.Is(err, storage.ErrConflict) {
				return &RequeueAfter{After: 100 * time.Millisecond, Reason: "node conflict"}
			}
			return err
		}
	}
	if fresh && oldPhase == v1.NodeNotReady && node.Status.Phase == v1.NodeReady {
		rt.Emit(ctx, &v1.Event{
			Type: v1.EventNormal, Reason: "NodeReady", Severity: v1.SeverityInfo, Source: "node-controller",
			Message: fmt.Sprintf("node %s is ready and reporting heartbeats again", node.Metadata.Name),
			Kind:    v1.KindNode, Name: node.Metadata.Name,
		})
	}
	if !fresh && oldPhase == v1.NodeReady && node.Status.Phase == v1.NodeNotReady {
		rt.Emit(ctx, &v1.Event{
			Type: v1.EventWarning, Reason: "NodeNotReady", Severity: v1.SeverityCritical, Source: "node-controller",
			Message: fmt.Sprintf("node %s stopped reporting heartbeats (%s)", node.Metadata.Name, node.Status.Message),
			Kind:    v1.KindNode, Name: node.Metadata.Name,
		})
	}

	// Mark allocations on a stale node as Lost. The allocation controller
	// restarts them according to each workload's restart policy.
	if !fresh {
		for _, a := range nodeAllocs {
			reason := "NodeLost"
			msg := fmt.Sprintf("node %s stopped reporting heartbeats; workload state on the node is unknown", node.Metadata.Name)
			a.Status.Phase = v1.AllocLost
			a.Status.FailureReason = reason
			a.Status.Message = msg
			a.Status.Health = "Unknown"
			a.Status.LastFailure = &v1.FailureInfo{Reason: reason, Message: msg, OccurredAt: now, Node: node.Metadata.Name}
			a.Status.LastReportedAt = now
			if err := storage.Allocations.Update(ctx, rt.Store, a); err != nil {
				if errors.Is(err, storage.ErrConflict) {
					return err
				}
				return err
			}
			rt.Emit(ctx, &v1.Event{
				Type: v1.EventWarning, Reason: "AllocationLost", Severity: v1.SeverityCritical, Source: "node-controller",
				Message: fmt.Sprintf("allocation %s was running on lost node %s", a.Metadata.Name, node.Metadata.Name),
				Kind:    v1.KindAllocation, Namespace: a.Metadata.Namespace, Name: a.Metadata.Name,
				Labels: map[string]string{"workload": a.Spec.Workload},
			})
		}
	}
	return nil
}

// setNodeCondition updates one condition and reports whether it changed.
func setNodeCondition(node *v1.Node, typ, status, reason, message string, now time.Time) bool {
	for i := range node.Status.Conditions {
		c := &node.Status.Conditions[i]
		if c.Type == typ {
			if c.Status == status && c.Reason == reason && c.Message == message {
				return false
			}
			if c.Status != status {
				c.LastTransitionTime = now
			}
			c.Status = status
			c.Reason = reason
			c.Message = message
			return true
		}
	}
	node.Status.Conditions = append(node.Status.Conditions, v1.Condition{Type: typ, Status: status, Reason: reason, Message: message, LastTransitionTime: now})
	return true
}
