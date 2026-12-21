package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

// --- Runtime overview ---

type runtimeNodeState struct {
	Node      string `json:"node"`
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Message   string `json:"message,omitempty"`
}

type runtimeOverviewEntry struct {
	Name             string             `json:"name"`
	Description      string             `json:"description"`
	Implemented      bool               `json:"implemented"`
	AvailableCount   int                `json:"availableNodes"`
	UnavailableCount int                `json:"unavailableNodes"`
	AbsentCount      int                `json:"nodesWithoutRuntime"`
	Nodes            []runtimeNodeState `json:"nodes"`
}

func (s *Server) handleRuntimeOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	descs := []struct{ name, desc string }{
		{v1.RuntimeProcess, "Runs workloads as direct child processes in their own process group and captures stdout/stderr to a per-allocation log file. Resource usage comes from /proc. Available on every POSIX node."},
		{v1.RuntimeDocker, "Runs workloads as Docker containers through the Docker CLI, with CPU and memory limits, inspect-based health and stats-based usage. Available when a Docker daemon is reachable from the agent."},
	}
	entries := make([]runtimeOverviewEntry, 0, len(descs))
	for _, d := range descs {
		e := runtimeOverviewEntry{Name: d.name, Description: d.desc, Implemented: true, Nodes: []runtimeNodeState{}}
		for _, n := range nodes {
			found := false
			for _, rt := range n.Status.Runtimes {
				if rt.Name != d.name {
					continue
				}
				found = true
				e.Nodes = append(e.Nodes, runtimeNodeState{Node: n.Metadata.Name, Available: rt.Available, Version: rt.Version, Message: rt.Message})
				if rt.Available {
					e.AvailableCount++
				} else {
					e.UnavailableCount++
				}
			}
			if !found {
				e.AbsentCount++
			}
		}
		sort.Slice(e.Nodes, func(i, j int) bool { return e.Nodes[i].Node < e.Nodes[j].Node })
		entries = append(entries, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runtimes": entries,
		"interface": map[string]any{
			"package": "pkg/runtime",
			"type":    "Runtime",
			"methods": []string{"Name()", "Probe(ctx)", "Start(ctx, spec)", "Inspect(ctx, handle)", "Logs(ctx, handle, cursor)", "Stop(ctx, handle, grace)", "Remove(ctx, handle)"},
			"note":    "New runtimes implement pkg/runtime.Runtime. Containerd, Podman and specialised environments can be added without changing controllers or the API.",
		},
	})
}

// --- Cluster metrics ---

type clusterMetricsResponse struct {
	CollectedAt time.Time `json:"collectedAt"`
	Nodes       struct {
		Total                  int     `json:"total"`
		Ready                  int     `json:"ready"`
		NotReady               int     `json:"notReady"`
		CPUCapacityMilli       int64   `json:"cpuCapacityMilli"`
		CPUAllocatedMilli      int64   `json:"cpuAllocatedMilli"`
		CPUUsedMilli           int64   `json:"cpuUsedMilli"`
		CPUAllocatedPercent    float64 `json:"cpuAllocatedPercent"`
		CPUUsedPercent         float64 `json:"cpuUsedPercent"`
		MemoryCapacityBytes    int64   `json:"memoryCapacityBytes"`
		MemoryAllocatedBytes   int64   `json:"memoryAllocatedBytes"`
		MemoryUsedBytes        int64   `json:"memoryUsedBytes"`
		MemoryAllocatedPercent float64 `json:"memoryAllocatedPercent"`
		MemoryUsedPercent      float64 `json:"memoryUsedPercent"`
	} `json:"nodes"`
	Workloads struct {
		Total    int `json:"total"`
		Running  int `json:"running"`
		Degraded int `json:"degraded"`
		Pending  int `json:"pending"`
		Failed   int `json:"failed"`
	} `json:"workloads"`
	Allocations struct {
		Total   int            `json:"total"`
		ByPhase map[string]int `json:"byPhase"`
	} `json:"allocations"`
	Scheduler struct {
		PendingAllocations       int   `json:"pendingAllocations"`
		TrackedDecisions         int   `json:"trackedDecisions"`
		LastDecisionDurationUsec int64 `json:"lastDecisionDurationUsec,omitempty"`
	} `json:"scheduler"`
	Intelligence struct {
		OpenRecommendations int            `json:"openRecommendations"`
		BySeverity          map[string]int `json:"bySeverity"`
		ByKind              map[string]int `json:"byKind"`
		Anomalies           int            `json:"anomalies"`
		LastRefresh         *time.Time     `json:"lastRefresh,omitempty"`
	} `json:"intelligence"`
	Automation map[string]any `json:"automation"`
}

func pct(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(int(1000*float64(part)/float64(total)+0.5)) / 10
}

func (s *Server) handleClusterMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var resp clusterMetricsResponse
	resp.CollectedAt = time.Now().UTC()
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	for _, n := range nodes {
		resp.Nodes.Total++
		if n.Status.Phase == v1.NodeReady {
			resp.Nodes.Ready++
		} else {
			resp.Nodes.NotReady++
		}
		resp.Nodes.CPUCapacityMilli += n.Status.Capacity.CPU
		resp.Nodes.MemoryCapacityBytes += n.Status.Capacity.Memory
		resp.Nodes.CPUAllocatedMilli += n.Status.Allocated.CPU
		resp.Nodes.MemoryAllocatedBytes += n.Status.Allocated.Memory
		resp.Nodes.CPUUsedMilli += n.Status.Usage.CPUUsedMilli
		resp.Nodes.MemoryUsedBytes += n.Status.Usage.MemoryUsedBytes
	}
	resp.Nodes.CPUAllocatedPercent = pct(resp.Nodes.CPUAllocatedMilli, resp.Nodes.CPUCapacityMilli)
	resp.Nodes.CPUUsedPercent = pct(resp.Nodes.CPUUsedMilli, resp.Nodes.CPUCapacityMilli)
	resp.Nodes.MemoryAllocatedPercent = pct(resp.Nodes.MemoryAllocatedBytes, resp.Nodes.MemoryCapacityBytes)
	resp.Nodes.MemoryUsedPercent = pct(resp.Nodes.MemoryUsedBytes, resp.Nodes.MemoryCapacityBytes)
	// Used percentages: CPU is measured usage relative to total capacity;
	// memory usage is relative to total memory capacity.
	resp.Nodes.CPUUsedPercent = pct(resp.Nodes.CPUUsedMilli, resp.Nodes.CPUCapacityMilli)

	workloads, err := storage.Workloads.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	for _, wl := range workloads {
		resp.Workloads.Total++
		switch wl.Status.Phase {
		case v1.WorkloadRunning:
			resp.Workloads.Running++
		case v1.WorkloadDegraded:
			resp.Workloads.Degraded++
		case v1.WorkloadPending:
			resp.Workloads.Pending++
		case v1.WorkloadFailed:
			resp.Workloads.Failed++
		}
	}
	allocs, err := storage.Allocations.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	resp.Allocations.ByPhase = map[string]int{}
	for _, a := range allocs {
		resp.Allocations.Total++
		resp.Allocations.ByPhase[a.Status.Phase]++
		if a.Status.Phase == v1.AllocPending && a.Spec.Node == "" {
			resp.Scheduler.PendingAllocations++
		}
	}
	decisions, _ := storage.SchedulerDecisions.List(ctx, s.store, "")
	resp.Scheduler.TrackedDecisions = len(decisions)
	var latest time.Time
	for _, d := range decisions {
		if d.Metadata.UpdatedAt.After(latest) {
			latest = d.Metadata.UpdatedAt
			resp.Scheduler.LastDecisionDurationUsec = d.Spec.DurationUsec
		}
	}
	recs, _ := storage.Recommendations.List(ctx, s.store, "")
	resp.Intelligence.BySeverity = map[string]int{}
	resp.Intelligence.ByKind = map[string]int{}
	for _, rec := range recs {
		if rec.Status.State == "dismissed" {
			continue
		}
		resp.Intelligence.OpenRecommendations++
		resp.Intelligence.BySeverity[rec.Spec.Severity]++
		resp.Intelligence.ByKind[rec.Spec.Kind]++
	}
	a := s.intel.Assessment(ctx)
	resp.Intelligence.Anomalies = len(a.Anomalies)
	if !a.GeneratedAt.IsZero() {
		t := a.GeneratedAt
		resp.Intelligence.LastRefresh = &t
	}
	h := s.automation.Health(ctx)
	resp.Automation = map[string]any{
		"actionsLastHour": h.ActionsLastHour, "pendingApprovals": h.PendingApprovals,
		"enabledPolicies": h.EnabledPolicies, "lastEvaluatedAt": h.LastEvaluatedAt,
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMetricHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	name := q.Get("name")
	namespace := q.Get("namespace")
	metric := q.Get("metric")
	if metric == "" {
		metric = "cpuPercent"
	}
	window := queryInt(r, "windowSeconds", 1800)
	if window < 60 {
		window = 60
	}
	if window > 24*3600 {
		window = 24 * 3600
	}
	limit := queryInt(r, "limit", 300)
	if limit <= 0 || limit > 2000 {
		limit = 300
	}
	now := time.Now().UTC()
	since := now.Add(-time.Duration(window) * time.Second)
	type point struct {
		Timestamp time.Time `json:"timestamp"`
		Value     float64   `json:"value"`
	}
	valueOf := func(m v1.MetricSample) (float64, bool) {
		switch metric {
		case "cpuPercent":
			return m.CPUPercent, true
		case "memoryPercent":
			return m.MemoryPercent, true
		case "cpuUsedMilli":
			return float64(m.CPUUsedMilli), true
		case "memoryUsedBytes":
			return float64(m.MemoryUsedBytes), true
		}
		return 0, false
	}
	var points []point
	switch kind {
	case "node":
		if name == "" {
			writeError(w, http.StatusBadRequest, "BadRequest", "name is required for kind=node")
			return
		}
		if _, ok := valueOf(v1.MetricSample{}); !ok {
			writeError(w, http.StatusBadRequest, "BadRequest", "metric must be one of: cpuPercent, memoryPercent, cpuUsedMilli, memoryUsedBytes")
			return
		}
		samples, err := s.store.ListSamples(r.Context(), storage.SampleFilter{Kind: "node", Name: name, Since: since, Limit: 2000})
		if err != nil {
			writeStorageError(w, err)
			return
		}
		for _, sm := range samples {
			v, _ := valueOf(sm)
			points = append(points, point{Timestamp: sm.Timestamp, Value: v})
		}
	case "allocation":
		if name == "" || namespace == "" {
			writeError(w, http.StatusBadRequest, "BadRequest", "name and namespace are required for kind=allocation")
			return
		}
		if _, ok := valueOf(v1.MetricSample{}); !ok {
			writeError(w, http.StatusBadRequest, "BadRequest", "metric must be one of: cpuPercent, memoryPercent, cpuUsedMilli, memoryUsedBytes")
			return
		}
		samples, err := s.store.ListSamples(r.Context(), storage.SampleFilter{Kind: "allocation", Name: name, Namespace: namespace, Since: since, Limit: 2000})
		if err != nil {
			writeStorageError(w, err)
			return
		}
		for _, sm := range samples {
			v, _ := valueOf(sm)
			points = append(points, point{Timestamp: sm.Timestamp, Value: v})
		}
	case "cluster":
		samples, err := s.store.ListSamples(r.Context(), storage.SampleFilter{Kind: "node", Since: since, Limit: 5000})
		if err != nil {
			writeStorageError(w, err)
			return
		}
		type bucket struct {
			sum float64
			n   int
			ts  time.Time
		}
		buckets := map[int64]*bucket{}
		bucketSize := 15 * time.Second
		for _, sm := range samples {
			v, ok := valueOf(sm)
			if !ok {
				writeError(w, http.StatusBadRequest, "BadRequest", "metric must be one of: cpuPercent, memoryPercent, cpuUsedMilli, memoryUsedBytes")
				return
			}
			key := sm.Timestamp.UnixNano() / int64(bucketSize)
			b := buckets[key]
			if b == nil {
				b = &bucket{ts: time.Unix(0, key*int64(bucketSize)).UTC()}
				buckets[key] = b
			}
			if metric == "cpuUsedMilli" || metric == "memoryUsedBytes" {
				b.sum += v
			} else {
				b.sum += v
				b.n++
			}
		}
		keys := make([]int64, 0, len(buckets))
		for k := range buckets {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		for _, k := range keys {
			b := buckets[k]
			denom := 1
			if b.n > 0 {
				denom = b.n
			}
			points = append(points, point{Timestamp: b.ts, Value: float64(b.sum) / float64(denom)})
		}
		if len(points) > limit {
			points = points[len(points)-limit:]
		}
	default:
		writeError(w, http.StatusBadRequest, "BadRequest", "kind must be one of: node, allocation, cluster")
		return
	}
	if points == nil {
		points = []point{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kind": kind, "name": name, "namespace": namespace, "metric": metric,
		"windowSeconds": window, "bucketSeconds": map[string]int{"node": 0, "allocation": 0, "cluster": 15}[kind],
		"points": points,
	})
}

// --- System ---

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats, _ := s.store.Stats(ctx)
	a := s.intel.Assessment(ctx)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	ctl := s.ctlManager.Status()
	intelSummary := map[string]any{
		"enabled": s.cfg.EnableIntelligence, "intervalSeconds": s.intel.Interval.Seconds(),
		"lastRefresh": a.GeneratedAt, "lastError": a.LastError, "forecastNodes": len(a.NodeForecasts), "anomalies": len(a.Anomalies),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":       version.Get(),
		"serverTime":    time.Now().UTC(),
		"startedAt":     s.started.UTC(),
		"uptimeSeconds": time.Since(s.started).Seconds(),
		"server": map[string]any{
			"listenAddr": s.cfg.ListenAddr, "tlsEnabled": s.cfg.TLSCertFile != "", "mtlsEnabled": s.cfg.ClientCAFile != "",
			"dashboardConfigured": s.cfg.WebDir != "", "dataDir": s.cfg.DataDir,
		},
		"storage": stats,
		"components": map[string]any{
			"api":          map[string]any{"enabled": true},
			"controllers":  map[string]any{"enabled": s.cfg.EnableControllers, "items": ctl},
			"intelligence": intelSummary,
			"automation":   map[string]any{"enabled": s.cfg.EnableAutomation, "health": s.automation.Health(ctx)},
		},
		"go": map[string]any{"version": runtime.Version(), "numCPU": runtime.NumCPU(), "goroutines": runtime.NumGoroutine(),
			"allocBytes": mem.Alloc, "sysBytes": mem.Sys, "numGC": mem.NumGC},
		"federation": map[string]any{"status": "not implemented", "note": "Clusters, node cluster IDs and per-cluster status exist as a foundation. Multi-cluster scheduling, federation and control-plane HA are not implemented yet."},
	})
}

type healthCheckItem struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // ok | warn | fail
	Message string `json:"message"`
}

func (s *Server) handleSystemHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var checks []healthCheckItem
	overall := "ok"
	add := func(name, status, msg string) {
		checks = append(checks, healthCheckItem{Name: name, Status: status, Message: msg})
		if status == "fail" {
			overall = "unhealthy"
		} else if status == "warn" && overall == "ok" {
			overall = "degraded"
		}
	}
	if rev, err := s.store.Revision(ctx); err != nil {
		add("storage", "fail", "storage is not readable: "+err.Error())
	} else {
		add("storage", "ok", fmt.Sprintf("storage is readable at revision %d", rev))
	}
	if s.cfg.EnableControllers {
		unhealthy := 0
		stalled := 0
		for _, st := range s.ctlManager.Status() {
			if st.Stalled {
				stalled++
			}
			if !st.Healthy {
				unhealthy++
			}
		}
		switch {
		case stalled > 0:
			add("controllers", "warn", fmt.Sprintf("%d controller(s) appear stalled", stalled))
		case unhealthy > 0:
			add("controllers", "warn", fmt.Sprintf("%d controller(s) report repeated errors", unhealthy))
		default:
			add("controllers", "ok", "all controllers are making progress")
		}
	} else {
		add("controllers", "warn", "controllers are disabled: workloads are not reconciled")
	}
	nodes, _ := storage.Nodes.List(ctx, s.store, "")
	ready := 0
	for _, n := range nodes {
		if n.Status.Phase == v1.NodeReady {
			ready++
		}
	}
	switch {
	case len(nodes) == 0:
		add("nodes", "warn", "no nodes are registered; start bowline-agent to add capacity")
	case ready == 0:
		add("nodes", "fail", fmt.Sprintf("0 of %d nodes are ready", len(nodes)))
	case ready < len(nodes):
		add("nodes", "warn", fmt.Sprintf("%d of %d nodes are ready", ready, len(nodes)))
	default:
		add("nodes", "ok", fmt.Sprintf("all %d nodes are ready", ready))
	}
	if s.cfg.EnableIntelligence {
		a := s.intel.Assessment(ctx)
		if a.LastError != "" {
			add("intelligence", "warn", "last intelligence refresh failed: "+a.LastError)
		} else {
			add("intelligence", "ok", "intelligence engine is refreshing")
		}
	} else {
		add("intelligence", "warn", "intelligence engine is disabled")
	}
	if s.cfg.EnableAutomation {
		h := s.automation.Health(ctx)
		if h.LastError != "" {
			add("automation", "warn", "last automation evaluation failed: "+h.LastError)
		} else if h.PendingApprovals > 0 {
			add("automation", "ok", fmt.Sprintf("%d approval(s) are waiting for an operator decision", h.PendingApprovals))
		} else {
			add("automation", "ok", "automation engine is evaluating policies")
		}
	} else {
		add("automation", "warn", "automation engine is disabled")
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": overall, "checks": checks, "time": time.Now().UTC()})
}

func (s *Server) handleSystemControllers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"controllers": s.ctlManager.Status(),
		"automation":  s.automation.Health(r.Context()),
		"intelligence": map[string]any{
			"enabled": s.cfg.EnableIntelligence, "intervalSeconds": s.intel.Interval.Seconds(),
		},
	})
}

type diagCheck struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Status   string `json:"status"` // ok | info | warn | fail
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Remedy   string `json:"remedy,omitempty"`
}

func (s *Server) handleSystemDiagnostics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	var checks []diagCheck
	add := func(id, cat, status, title, detail, remedy string) {
		checks = append(checks, diagCheck{ID: id, Category: cat, Status: status, Title: title, Detail: detail, Remedy: remedy})
	}
	stats, err := s.store.Stats(ctx)
	if err != nil {
		add("storage.read", "storage", "fail", "Storage is not readable", err.Error(), "Check that the data directory exists, has free space and is writable by the server process.")
	} else {
		add("storage.read", "storage", "ok", "Storage is readable", fmt.Sprintf("Database at revision %d holds %d log lines, %d events and %d metric samples (%d bytes).", stats.Revision, stats.LogLines, stats.Events, stats.MetricSamples, stats.FileSizeBytes), "")
		add("storage.backup", "storage", "info", "Backups are a manual step", "GET /api/v1/system/backup downloads a consistent SQLite snapshot. To restore, stop the server and replace bowline.db with the backup file (delete bowline.db-wal and bowline.db-shm first).", "")
	}

	if s.cfg.EnableControllers {
		for _, st := range s.ctlManager.Status() {
			switch {
			case st.Stalled:
				add("controller."+st.Name, "controllers", "fail", fmt.Sprintf("Controller %s appears stalled", st.Name), fmt.Sprintf("No reconcile completed recently. Queue depth %d, errors %d, last error: %s", st.QueueDepth, st.Errors, st.LastError), "Check server logs for panics or slow storage. Restart the server if the controller does not recover.")
			case st.ConsecutiveErrors >= 3:
				add("controller."+st.Name, "controllers", "warn", fmt.Sprintf("Controller %s has repeated errors", st.Name), fmt.Sprintf("%d consecutive errors. Last error: %s", st.ConsecutiveErrors, st.LastError), "Inspect the last error and the affected resources.")
			}
		}
		if len(checks) == 1 || !hasCategory(checks, "controllers") {
			add("controllers.healthy", "controllers", "ok", "All controllers are making progress", fmt.Sprintf("%d controllers are running with work queues and periodic resyncs.", len(s.ctlManager.Status())), "")
		}
	} else {
		add("controllers.disabled", "controllers", "warn", "Controllers are disabled", "Workloads will not be reconciled to their desired replica count.", "Start the server without --disable-controllers.")
	}

	nodes, _ := storage.Nodes.List(ctx, s.store, "")
	if len(nodes) == 0 {
		add("nodes.registered", "nodes", "warn", "No nodes are registered", "Workloads cannot be placed without a node.", "Start an agent: bowline-agent --server <url> --token <join-token> --name <node-name>.")
	}
	ready := 0
	for _, n := range nodes {
		if n.Status.Phase == v1.NodeReady {
			ready++
			last := n.Status.HeartbeatAt
			if !last.IsZero() && now.Sub(last) > s.cfg.NodeTimeout/2 {
				add("node.heartbeat."+n.Metadata.Name, "nodes", "warn", fmt.Sprintf("Node %s heartbeats are slow", n.Metadata.Name), fmt.Sprintf("Last heartbeat was %s ago (timeout %s).", now.Sub(last).Round(time.Second), s.cfg.NodeTimeout), "Check network latency between the agent and the API server.")
			}
		} else {
			add("node.notready."+n.Metadata.Name, "nodes", "warn", fmt.Sprintf("Node %s is %s", n.Metadata.Name, n.Status.Phase), n.Status.Message, "Check that bowline-agent is running on the node and can reach the API server.")
		}
	}
	if len(nodes) > 0 && ready == len(nodes) && !hasCategory(checks, "nodes") {
		add("nodes.ready", "nodes", "ok", "All nodes are ready", fmt.Sprintf("%d nodes report current heartbeats.", ready), "")
	}

	allocs, _ := storage.Allocations.List(ctx, s.store, "")
	pendingOld := 0
	var pendingNames []string
	for _, a := range allocs {
		if a.Status.Phase == v1.AllocPending && a.Spec.Node == "" && now.Sub(a.Metadata.CreatedAt) > 15*time.Second {
			pendingOld++
			if len(pendingNames) < 3 {
				pendingNames = append(pendingNames, a.Metadata.Namespace+"/"+a.Metadata.Name)
			}
		}
	}
	if pendingOld > 0 {
		detail := fmt.Sprintf("%d allocation(s) have been pending for more than 15s (%s).", pendingOld, strings.Join(pendingNames, ", "))
		reason := ""
		if dec, err := storage.SchedulerDecisions.Get(ctx, s.store, v1.DefaultNamespace, "alloc-"+strings.TrimPrefix(pendingNames[0], v1.DefaultNamespace+"/")); err == nil {
			reason = " Scheduler reason: " + dec.Spec.Reason
		}
		add("scheduler.pending", "scheduler", "warn", "Allocations are waiting to be scheduled", detail+reason, "Add capacity, relax nodeSelector/affinity constraints or reduce resource requests.")
	}

	workloads, _ := storage.Workloads.List(ctx, s.store, "")
	badWorkloads := 0
	for _, wl := range workloads {
		if wl.Status.Phase == v1.WorkloadDegraded || wl.Status.Phase == v1.WorkloadFailed {
			badWorkloads++
			add("workload."+wl.Metadata.Namespace+"/"+wl.Metadata.Name, "workloads", "warn", fmt.Sprintf("Workload %s/%s is %s", wl.Metadata.Namespace, wl.Metadata.Name, wl.Status.Phase), wl.Status.Message, "Open the workload and review its incident summary, recent events and logs.")
		}
	}
	if len(workloads) > 0 && badWorkloads == 0 {
		add("workloads.healthy", "workloads", "ok", "All workloads are at their desired state", fmt.Sprintf("%d workloads are running with ready replicas.", len(workloads)), "")
	}

	if s.cfg.EnableAutomation {
		h := s.automation.Health(ctx)
		if h.LastError != "" {
			add("automation.eval", "automation", "warn", "Automation evaluation failed", h.LastError, "Inspect the server logs for the evaluation error.")
		}
		if h.PendingApprovals > 0 {
			add("automation.approvals", "automation", "info", fmt.Sprintf("%d action(s) need approval", h.PendingApprovals), "High-impact actions wait for an operator decision in Automation > Approvals.", "Review and approve or reject the requests.")
		}
		if h.EnabledPolicies == 0 {
			add("automation.nopolicy", "automation", "info", "No automation policy is enabled", "Autonomous operations are inactive.", "Enable or create a policy in Automation > Policies.")
		}
	} else {
		add("automation.disabled", "automation", "warn", "Automation engine is disabled", "Autonomous recovery actions are inactive.", "Start the server without --disable-automation.")
	}

	if s.cfg.EnableIntelligence {
		a := s.intel.Assessment(ctx)
		if a.LastError != "" {
			add("intelligence.refresh", "intelligence", "warn", "Intelligence refresh failed", a.LastError, "Inspect the server logs for the refresh error.")
		}
		openCritical := 0
		recs, _ := storage.Recommendations.List(ctx, s.store, "")
		for _, rec := range recs {
			if rec.Status.State != "dismissed" && rec.Spec.Severity == v1.SeverityCritical {
				openCritical++
			}
		}
		if openCritical > 0 {
			add("intelligence.critical", "intelligence", "warn", fmt.Sprintf("%d critical recommendation(s) are open", openCritical), "The intelligence engine reports critical conditions.", "Open Infrastructure Intelligence and review each recommendation with its evidence.")
		}
	}

	counts := map[string]int{"ok": 0, "info": 0, "warn": 0, "fail": 0}
	overall := "ok"
	for _, c := range checks {
		counts[c.Status]++
		if c.Status == "fail" {
			overall = "attention required"
		} else if c.Status == "warn" && overall == "ok" {
			overall = "attention recommended"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"generatedAt": now.UTC(), "overall": overall, "summary": counts, "checks": checks})
}

func hasCategory(checks []diagCheck, cat string) bool {
	for _, c := range checks {
		if c.Category == cat {
			return true
		}
	}
	return false
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"server": map[string]any{
			"listenAddr": s.cfg.ListenAddr, "tlsEnabled": s.cfg.TLSCertFile != "", "mtlsEnabled": s.cfg.ClientCAFile != "",
			"webDirConfigured": s.cfg.WebDir != "", "dataDir": s.cfg.DataDir,
			"tokenTTLSeconds": s.cfg.TokenTTL.Seconds(),
		},
		"components": map[string]any{
			"controllers": s.cfg.EnableControllers, "intelligence": s.cfg.EnableIntelligence, "automation": s.cfg.EnableAutomation,
		},
		"limits": map[string]any{
			"maxRequestBodyBytes": maxBodyBytes, "rateLimitPerSecond": s.cfg.RateLimitPerSecond, "rateLimitBurst": s.cfg.RateLimitBurst,
			"nodeTimeoutSeconds": s.cfg.NodeTimeout.Seconds(), "eventRetentionHours": s.cfg.EventRetention.Hours(),
			"sampleRetentionHours": s.cfg.SampleRetention.Hours(), "maxLogLinesPerAllocation": s.cfg.MaxLogLines,
			"changeLogLimit": s.cfg.ChangeLogLimit,
		},
		"security": map[string]any{
			"authentication": "JWT HS256 bearer tokens (12h default) for users; per-node credentials for agents; join token for registration",
			"authorization":  "RBAC roles bound to users; deny by default",
			"secrets":        "AES-256-GCM at rest; values are never returned by the API",
			"audit":          "All mutations, authentication events and access to secrets, access and audit resources are recorded",
			"agentTransport": "Bearer node credential; optional mutual TLS when --client-ca is configured (agents must present a verified client certificate)",
			"defaultPolicy":  "Only failed allocations with restartPolicy Never are rescheduled automatically; cordon, drain, restart and scale require operator approval",
		},
		"note": "Secrets (JWT signing key, encryption key, join token, admin password) are never returned by this endpoint.",
	})
}

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := fmt.Sprintf("bowline-backup-%s.db", time.Now().UTC().Format("20060102-150405"))
	dest := filepath.Join(s.cfg.DataDir, name)
	if err := s.store.Backup(ctx, dest); err != nil {
		s.log.Error("backup failed", "error", err)
		writeError(w, http.StatusInternalServerError, "BackupFailed", "could not create a consistent backup")
		return
	}
	defer os.Remove(dest)
	f, err := os.Open(dest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "BackupFailed", "backup file could not be opened")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "BackupFailed", "backup file could not be read")
		return
	}
	setAudit(r, "", name, "backup snapshot downloaded")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

// --- Watch stream ---

var watchKindResources = map[string]string{
	v1.KindWorkload:          "workloads",
	v1.KindNode:              "nodes",
	v1.KindAllocation:        "allocations",
	v1.KindCluster:           "clusters",
	v1.KindSchedulerDecision: "scheduler",
	v1.KindRecommendation:    "recommendations",
	v1.KindAutomationPolicy:  "automation",
	v1.KindAutomationAction:  "automation",
	v1.KindApproval:          "approvals",
	v1.KindEvent:             "events",
}

type watchEvent struct {
	Type      string          `json:"type"` // ADDED | MODIFIED | DELETED | HEARTBEAT | RESYNC
	Revision  int64           `json:"revision"`
	Kind      string          `json:"kind,omitempty"`
	Namespace string          `json:"namespace,omitempty"`
	Name      string          `json:"name,omitempty"`
	Object    json.RawMessage `json:"object,omitempty"`
	Event     *v1.Event       `json:"event,omitempty"`
	Timestamp time.Time       `json:"timestamp,omitempty"`
}

// handleWatch streams resource changes as newline-delimited JSON. Each
// connection receives only the kinds the caller is allowed to watch. If the
// requested revision is older than the retained change log, a RESYNC event is
// sent and streaming continues from the current revision.
func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, "Unauthorized", "watch requires an authenticated user")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "InternalError", "streaming is not supported by this connection")
		return
	}
	q := r.URL.Query()
	var requested map[string]bool
	if raw := strings.TrimSpace(q.Get("kinds")); raw != "" && raw != "all" {
		requested = map[string]bool{}
		for _, k := range strings.Split(raw, ",") {
			requested[strings.TrimSpace(k)] = true
		}
	}
	allowedKinds := map[string]bool{}
	for kind, resource := range watchKindResources {
		if requested != nil && !requested[kind] {
			continue
		}
		if allowed(p.Rules, resource, "watch") {
			allowedKinds[kind] = true
		}
	}
	if len(allowedKinds) == 0 {
		writeError(w, http.StatusForbidden, "Forbidden", "none of the requested kinds may be watched by this user")
		return
	}
	ctx := r.Context()
	current, err := s.store.Revision(ctx)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	cursor := current
	resync := false
	if since > 0 && since < current {
		if oldest, ok, err := s.store.OldestChangeRev(ctx); err == nil && ok && since < oldest-1 {
			resync = true
		} else {
			cursor = since
		}
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	writeEvent := func(ev watchEvent) bool {
		if err := enc.Encode(ev); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeEvent(watchEvent{Type: "HEARTBEAT", Revision: cursor, Timestamp: time.Now().UTC()}) {
		return
	}
	if resync {
		if !writeEvent(watchEvent{Type: "RESYNC", Revision: current, Timestamp: time.Now().UTC()}) {
			return
		}
	}
	notify := s.store.Notify()
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	deadline := time.Now().Add(time.Hour)
	lastWrite := time.Now()
	for {
		changes, err := s.store.ChangesSince(ctx, cursor, 200)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.log.Warn("watch stream read failed", "error", err)
		}
		sent := 0
		for _, c := range changes {
			if c.Revision > cursor {
				cursor = c.Revision
			}
			if !allowedKinds[c.Kind] {
				continue
			}
			ev := watchEvent{Type: c.Type, Revision: c.Revision, Kind: c.Kind, Namespace: c.Namespace, Name: c.Name, Timestamp: c.Timestamp}
			if c.Kind == v1.KindEvent && c.Event != nil {
				ev.Event = c.Event
			} else if c.Object != "" {
				ev.Object = json.RawMessage(c.Object)
			}
			if !writeEvent(ev) {
				return
			}
			sent++
			lastWrite = time.Now()
		}
		if len(changes) >= 200 {
			continue
		}
		if time.Now().After(deadline) {
			return
		}
		_ = sent
		select {
		case <-ctx.Done():
			return
		case <-notify:
		case <-poll.C:
		case <-heartbeat.C:
			if time.Since(lastWrite) >= 14*time.Second {
				if !writeEvent(watchEvent{Type: "HEARTBEAT", Revision: cursor, Timestamp: time.Now().UTC()}) {
					return
				}
				lastWrite = time.Now()
			}
		}
	}
}

// ensure context import is used.
var _ = context.Background
var _ = errors.Is
