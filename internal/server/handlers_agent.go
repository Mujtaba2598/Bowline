package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/auth"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/validation"
)

type registerRequest struct {
	JoinToken   string            `json:"joinToken"`
	Name        string            `json:"name"`
	Cluster     string            `json:"cluster,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	System      v1.SystemInfo     `json:"system"`
	Runtimes    []v1.RuntimeInfo  `json:"runtimes"`
	Capacity    v1.ResourceList   `json:"capacity"`
	Allocatable v1.ResourceList   `json:"allocatable,omitempty"`
}

// handleAgentRegister registers a node agent using the cluster join token and
// returns a per-node credential. The credential is shown once; only its hash
// is stored.
func (s *Server) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if !auth.ConstantTimeEqual(req.JoinToken, s.getJoinToken()) {
		time.Sleep(150 * time.Millisecond)
		s.auditEvent(r, &principal{Type: "anonymous", Name: "agent-register"}, "agents", "register", http.StatusUnauthorized, "", req.Name, "invalid join token")
		writeError(w, http.StatusUnauthorized, "InvalidJoinToken", "the join token is not valid")
		return
	}
	if fe := validation.ValidateName("name", req.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidNode", "name: "+fe.Message)
		return
	}
	if ferrs := validation.ValidateLabels("labels", req.Labels); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidNode", "label validation failed", ferrs)
		return
	}
	if req.Cluster == "" {
		req.Cluster = v1.DefaultCluster
	}
	ctx := r.Context()
	if _, err := storage.Clusters.Get(ctx, s.store, "", req.Cluster); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "InvalidNode", fmt.Sprintf("cluster %q does not exist", req.Cluster))
			return
		}
		writeStorageError(w, err)
		return
	}
	if req.Capacity.CPU <= 0 || req.Capacity.Memory <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidNode", "capacity.cpuMilli and capacity.memoryBytes must be greater than zero")
		return
	}
	allocatable := req.Allocatable
	if allocatable.IsZero() {
		allocatable = req.Capacity
	}
	if !allocatable.GTE(v1.ResourceList{CPU: 0, Memory: 0}) || allocatable.CPU > req.Capacity.CPU || allocatable.Memory > req.Capacity.Memory {
		allocatable = req.Capacity
	}
	for _, rt := range req.Runtimes {
		if rt.Name != v1.RuntimeProcess && rt.Name != v1.RuntimeDocker && rt.Name != "containerd" && rt.Name != "podman" {
			writeError(w, http.StatusUnprocessableEntity, "InvalidNode", fmt.Sprintf("unknown runtime %q", rt.Name))
			return
		}
	}

	now := time.Now().UTC()
	existing, err := storage.Nodes.Get(ctx, s.store, "", req.Name)
	isNew := false
	var node *v1.Node
	if errors.Is(err, storage.ErrNotFound) {
		isNew = true
		node = &v1.Node{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindNode},
			Metadata: v1.ObjectMeta{Name: req.Name, Labels: req.Labels},
			Spec:     v1.NodeSpec{Cluster: req.Cluster, Labels: req.Labels},
		}
	} else if err != nil {
		writeStorageError(w, err)
		return
	} else {
		node = existing
		if node.Spec.Labels == nil {
			node.Spec.Labels = map[string]string{}
		}
		for k, v := range req.Labels {
			node.Spec.Labels[k] = v
		}
	}
	node.Status.Phase = v1.NodeReady
	node.Status.Message = "agent registered"
	node.Status.RegisteredAt = now
	node.Status.HeartbeatAt = now
	node.Status.Capacity = req.Capacity
	node.Status.Allocatable = allocatable
	node.Status.Runtimes = req.Runtimes
	node.Status.SystemInfo = req.System
	node.Status.Conditions = []v1.Condition{{Type: "Ready", Status: "True", Reason: "AgentRegistered", Message: "agent registered and reporting", LastTransitionTime: now}}

	credential, err := randomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not generate node credential")
		return
	}
	if err := s.store.PutNodeCredential(ctx, req.Name, auth.HashToken(credential)); err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not store node credential")
		return
	}
	if isNew {
		if err := storage.Nodes.Create(ctx, s.store, node); err != nil {
			writeStorageError(w, err)
			return
		}
	} else {
		if err := storage.Nodes.Update(ctx, s.store, node); err != nil {
			writeStorageError(w, err)
			return
		}
	}
	s.auditEvent(r, &principal{Type: "agent", Name: req.Name}, "agents", "register", http.StatusOK, "", req.Name, "node registered")
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "NodeRegistered", Severity: v1.SeverityInfo, Source: "api", Actor: "agent:" + req.Name,
		Message: fmt.Sprintf("node %s registered in cluster %s (cpu=%dm memory=%s, runtimes=%s)", req.Name, req.Cluster, req.Capacity.CPU, formatBytes(req.Capacity.Memory), runtimeNames(req.Runtimes)),
		Kind:    v1.KindNode, Name: req.Name})
	writeJSON(w, http.StatusOK, map[string]any{
		"node":                     req.Name,
		"credential":               credential,
		"cluster":                  req.Cluster,
		"heartbeatIntervalSeconds": 2,
		"nodeTimeoutSeconds":       int(s.cfg.NodeTimeout.Seconds()),
		"serverTime":               now,
	})
}

func runtimeNames(rts []v1.RuntimeInfo) string {
	names := make([]string, 0, len(rts))
	for _, r := range rts {
		state := r.Name
		if !r.Available {
			state += "(unavailable)"
		}
		names = append(names, state)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ",")
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%dB", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

type heartbeatRequest struct {
	System       *v1.SystemInfo   `json:"system,omitempty"`
	Runtimes     []v1.RuntimeInfo `json:"runtimes,omitempty"`
	Capacity     *v1.ResourceList `json:"capacity,omitempty"`
	Allocatable  *v1.ResourceList `json:"allocatable,omitempty"`
	Usage        v1.NodeUsage     `json:"usage"`
	AgentTime    time.Time        `json:"agentTime,omitempty"`
	AgentVersion string           `json:"agentVersion,omitempty"`
}

func clampedUsage(u v1.NodeUsage) v1.NodeUsage {
	if u.CPUUsedMilli < 0 {
		u.CPUUsedMilli = 0
	}
	if u.MemoryUsedBytes < 0 {
		u.MemoryUsedBytes = 0
	}
	return u
}

func computePercentages(node *v1.Node) {
	alloc := node.Status.Allocatable
	if alloc.IsZero() {
		alloc = node.Status.Capacity
	}
	cpu := 0.0
	mem := 0.0
	if alloc.CPU > 0 {
		cpu = 100 * float64(node.Status.Usage.CPUUsedMilli) / float64(alloc.CPU)
	}
	if alloc.Memory > 0 {
		mem = 100 * float64(node.Status.Usage.MemoryUsedBytes) / float64(alloc.Memory)
	}
	if cpu > 100 {
		cpu = 100
	}
	if mem > 100 {
		mem = 100
	}
	node.Status.Usage.CPUPercent = cpu
	node.Status.Usage.MemoryPercent = mem
}

// handleHeartbeat records agent status and returns the allocations that the
// node should run.
func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req heartbeatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	// Retry on optimistic-lock conflicts with a fresh read.
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		node, err := storage.Nodes.Get(ctx, s.store, "", name)
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NodeNotFound", "this node is not registered; register again with the join token")
			return
		}
		if err != nil {
			lastErr = err
			continue
		}
		now := time.Now().UTC()
		node.Status.HeartbeatAt = now
		usage := clampedUsage(req.Usage)
		if req.Capacity != nil && req.Capacity.CPU > 0 && req.Capacity.Memory > 0 {
			node.Status.Capacity = *req.Capacity
		}
		if req.Allocatable != nil && req.Allocatable.CPU > 0 && req.Allocatable.Memory > 0 && req.Allocatable.CPU <= node.Status.Capacity.CPU && req.Allocatable.Memory <= node.Status.Capacity.Memory {
			node.Status.Allocatable = *req.Allocatable
		}
		if len(req.Runtimes) > 0 {
			node.Status.Runtimes = req.Runtimes
		}
		if req.System != nil {
			node.Status.SystemInfo = *req.System
		}
		if req.AgentVersion != "" {
			node.Status.SystemInfo.AgentVersion = req.AgentVersion
		}
		// Cap implausible usage values against capacity.
		alloc := node.Status.Allocatable
		if alloc.IsZero() {
			alloc = node.Status.Capacity
		}
		if alloc.CPU > 0 && usage.CPUUsedMilli > alloc.CPU {
			usage.CPUUsedMilli = alloc.CPU
		}
		if alloc.Memory > 0 && usage.MemoryUsedBytes > alloc.Memory {
			usage.MemoryUsedBytes = alloc.Memory
		}
		node.Status.Usage = usage
		computePercentages(node)
		if err := storage.Nodes.Update(ctx, s.store, node); err != nil {
			lastErr = err
			if errors.Is(err, storage.ErrConflict) {
				continue
			}
			break
		}
		lastErr = nil
		// Record a node metric sample.
		sample := v1.MetricSample{
			Timestamp: now, Kind: "node", Name: name,
			CPUUsedMilli: node.Status.Usage.CPUUsedMilli, MemoryUsedBytes: node.Status.Usage.MemoryUsedBytes,
			CPUPercent: node.Status.Usage.CPUPercent, MemoryPercent: node.Status.Usage.MemoryPercent,
			CPURequestMilli: node.Status.Allocated.CPU, MemoryRequestBytes: node.Status.Allocated.Memory,
		}
		if err := s.store.AppendSamples(ctx, []v1.MetricSample{sample}); err != nil {
			s.log.Warn("failed to store node metric sample", "node", name, "error", err)
		}
		break
	}
	if lastErr != nil {
		writeStorageError(w, lastErr)
		return
	}

	allocs, err := storage.Allocations.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	desired := make([]*v1.Allocation, 0)
	for _, a := range allocs {
		if a.Spec.Node != name {
			continue
		}
		switch a.Status.Phase {
		case v1.AllocScheduled, v1.AllocStarting, v1.AllocRunning:
			desired = append(desired, a)
		}
	}
	sort.SliceStable(desired, func(i, j int) bool {
		if desired[i].Metadata.Namespace != desired[j].Metadata.Namespace {
			return desired[i].Metadata.Namespace < desired[j].Metadata.Namespace
		}
		return desired[i].Metadata.Name < desired[j].Metadata.Name
	})

	// Include the workload's identity hints for log/event labels.
	type heartbeatAllocation struct {
		*v1.Allocation
		Cluster string `json:"cluster,omitempty"`
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node":                     name,
		"serverTime":               time.Now().UTC(),
		"heartbeatIntervalSeconds": 2,
		"allocations":              desired,
	})
}

type allocationStatusRequest struct {
	Phase         string             `json:"phase"`
	Message       string             `json:"message,omitempty"`
	PID           int                `json:"pid,omitempty"`
	ContainerID   string             `json:"containerId,omitempty"`
	ExitCode      *int               `json:"exitCode,omitempty"`
	FailureReason string             `json:"failureReason,omitempty"`
	Health        string             `json:"health,omitempty"`
	Usage         v1.AllocationUsage `json:"usage"`
	StartedAt     *time.Time         `json:"startedAt,omitempty"`
	FinishedAt    *time.Time         `json:"finishedAt,omitempty"`
}

func validAllocationPhase(p string) bool {
	switch p {
	case v1.AllocStarting, v1.AllocRunning, v1.AllocFailed, v1.AllocSucceeded:
		return true
	}
	return false
}

// handleAllocationStatus records a status report from the node agent that
// runs the allocation.
func (s *Server) handleAllocationStatus(w http.ResponseWriter, r *http.Request) {
	var req allocationStatusRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if !validAllocationPhase(req.Phase) {
		writeError(w, http.StatusUnprocessableEntity, "InvalidStatus", "phase must be one of: Starting, Running, Failed, Succeeded")
		return
	}
	ctx := r.Context()
	node := r.PathValue("name")
	ns := r.PathValue("namespace")
	name := r.PathValue("alloc")
	p := principalFrom(r)

	var oldPhase string
	var alloc *v1.Allocation
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		a, err := storage.Allocations.Get(ctx, s.store, ns, name)
		if errors.Is(err, storage.ErrNotFound) {
			// The allocation was deleted (workload removed, scale down or
			// reschedule). The agent should stop it.
			writeError(w, http.StatusNotFound, "AllocationNotFound", "this allocation no longer exists; stop the workload instance")
			return
		}
		if err != nil {
			lastErr = err
			continue
		}
		if a.Spec.Node != node {
			writeError(w, http.StatusForbidden, "Forbidden", "this allocation is not assigned to this node")
			return
		}
		oldPhase = a.Status.Phase
		now := time.Now().UTC()
		prevFailureReason := ""
		if a.Status.LastFailure != nil {
			prevFailureReason = a.Status.LastFailure.Reason
		}
		a.Status.Phase = req.Phase
		a.Status.Message = req.Message
		if req.PID > 0 {
			a.Status.PID = req.PID
		}
		if req.ContainerID != "" {
			a.Status.ContainerID = req.ContainerID
		}
		if req.Health != "" {
			a.Status.Health = req.Health
		}
		a.Status.Usage = req.Usage
		a.Status.LastReportedAt = now
		a.Status.RestartCount = a.Spec.RestartCount
		if req.StartedAt != nil {
			a.Status.StartedAt = req.StartedAt
		}
		if a.Status.StartedAt == nil && (req.Phase == v1.AllocRunning || req.Phase == v1.AllocStarting) {
			a.Status.StartedAt = &now
		}
		if req.Phase == v1.AllocFailed || req.Phase == v1.AllocSucceeded {
			a.Status.ExitCode = req.ExitCode
			a.Status.FinishedAt = req.FinishedAt
			if a.Status.FinishedAt == nil {
				a.Status.FinishedAt = &now
			}
			if req.Phase == v1.AllocFailed {
				reason := req.FailureReason
				if reason == "" {
					reason = "ExitNonZero"
				}
				a.Status.FailureReason = reason
				a.Status.LastFailure = &v1.FailureInfo{Reason: reason, Message: req.Message, ExitCode: req.ExitCode, OccurredAt: now, Node: node}
				a.Status.Health = "Unknown"
			} else {
				a.Status.FailureReason = ""
				a.Status.Health = "Unknown"
			}
		} else {
			a.Status.FailureReason = ""
			a.Status.ExitCode = nil
			a.Status.FinishedAt = nil
			// A restarted allocation starts a new attempt; clear stale failure data.
			if oldPhase == v1.AllocScheduled || oldPhase == v1.AllocPending || oldPhase == v1.AllocStarting {
				if a.Status.LastFailure != nil && a.Status.LastFailure.Reason == prevFailureReason && a.Spec.RestartCount > 0 {
					// Keep LastFailure for history.
				}
			}
		}
		if err := storage.Allocations.Update(ctx, s.store, a); err != nil {
			lastErr = err
			if errors.Is(err, storage.ErrConflict) {
				continue
			}
			break
		}
		lastErr = nil
		alloc = a
		break
	}
	if lastErr != nil {
		writeStorageError(w, lastErr)
		return
	}
	if alloc == nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not record status")
		return
	}
	now := time.Now().UTC()
	// Store an allocation metric sample.
	cpuPct := 0.0
	memPct := 0.0
	if alloc.Spec.Resources.Requests.CPU > 0 {
		cpuPct = 100 * float64(req.Usage.CPUUsedMilli) / float64(alloc.Spec.Resources.Requests.CPU)
	}
	if alloc.Spec.Resources.Requests.Memory > 0 {
		memPct = 100 * float64(req.Usage.MemoryUsedBytes) / float64(alloc.Spec.Resources.Requests.Memory)
	}
	if req.Phase == v1.AllocRunning {
		if err := s.store.AppendSamples(ctx, []v1.MetricSample{{
			Timestamp: now, Kind: "allocation", Name: alloc.Metadata.Name, Namespace: alloc.Metadata.Namespace,
			CPUUsedMilli: req.Usage.CPUUsedMilli, MemoryUsedBytes: req.Usage.MemoryUsedBytes,
			CPUPercent: cpuPct, MemoryPercent: memPct,
			CPURequestMilli: alloc.Spec.Resources.Requests.CPU, MemoryRequestBytes: alloc.Spec.Resources.Requests.Memory,
		}}); err != nil {
			s.log.Warn("failed to store allocation metric sample", "allocation", alloc.Metadata.Name, "error", err)
		}
	}

	// Emit lifecycle events on phase transitions.
	if oldPhase != req.Phase {
		actor := "agent:" + node
		labels := map[string]string{"workload": alloc.Spec.Workload, "node": node}
		switch req.Phase {
		case v1.AllocRunning:
			s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "AllocationStarted", Severity: v1.SeverityInfo, Source: "agent", Actor: actor,
				Message: fmt.Sprintf("allocation %s is running on node %s", alloc.Metadata.Name, node), Kind: v1.KindAllocation, Namespace: alloc.Metadata.Namespace, Name: alloc.Metadata.Name, Labels: labels})
		case v1.AllocSucceeded:
			s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "AllocationSucceeded", Severity: v1.SeverityInfo, Source: "agent", Actor: actor,
				Message: fmt.Sprintf("allocation %s completed successfully on node %s", alloc.Metadata.Name, node), Kind: v1.KindAllocation, Namespace: alloc.Metadata.Namespace, Name: alloc.Metadata.Name, Labels: labels})
		case v1.AllocFailed:
			codeText := ""
			if req.ExitCode != nil {
				codeText = fmt.Sprintf(" with exit code %d", *req.ExitCode)
			}
			s.emit(ctx, &v1.Event{Type: v1.EventWarning, Reason: "AllocationFailed", Severity: v1.SeverityWarning, Source: "agent", Actor: actor,
				Message: fmt.Sprintf("allocation %s failed on node %s%s: %s (%s)", alloc.Metadata.Name, node, codeText, req.Message, alloc.Status.FailureReason),
				Kind:    v1.KindAllocation, Namespace: alloc.Metadata.Namespace, Name: alloc.Metadata.Name, Labels: labels})
		}
	}
	_ = p
	w.WriteHeader(http.StatusNoContent)
}

type allocationLogsRequest struct {
	Lines []struct {
		Timestamp time.Time `json:"timestamp"`
		Stream    string    `json:"stream"`
		Message   string    `json:"message"`
	} `json:"lines"`
}

func (s *Server) handleAgentAllocationLogs(w http.ResponseWriter, r *http.Request) {
	var req allocationLogsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if len(req.Lines) > 500 {
		req.Lines = req.Lines[:500]
	}
	ctx := r.Context()
	node := r.PathValue("name")
	ns := r.PathValue("namespace")
	name := r.PathValue("alloc")
	alloc, err := storage.Allocations.Get(ctx, s.store, ns, name)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AllocationNotFound", "this allocation no longer exists; drop its logs")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if alloc.Spec.Node != node {
		writeError(w, http.StatusForbidden, "Forbidden", "this allocation is not assigned to this node")
		return
	}
	lines := make([]v1.LogLine, 0, len(req.Lines))
	for _, l := range req.Lines {
		stream := l.Stream
		if stream != "stderr" && stream != "system" && stream != "combined" {
			stream = "stdout"
		}
		msg := l.Message
		if len(msg) > 8192 {
			msg = msg[:8192] + "…(truncated)"
		}
		ts := l.Timestamp
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		lines = append(lines, v1.LogLine{
			Allocation: name, Workload: alloc.Spec.Workload, Namespace: ns, Node: node,
			Stream: stream, Message: msg, Timestamp: ts,
		})
	}
	if err := s.store.AppendLogs(ctx, lines); err != nil {
		writeStorageError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ensure context import used by helpers in this file.
var _ = context.Background
