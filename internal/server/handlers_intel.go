package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/intel"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
	"github.com/Mujtaba2598/Bowline/pkg/validation"
)

// --- Scheduler ---

func (s *Server) handleSchedulerPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":      scheduler.Describe(),
		"description": "The scheduler filters infeasible nodes with hard constraints, then scores feasible nodes with fixed strategy weights. Scores are deterministic; ties go to the alphabetically first node. Every decision is persisted with per-node candidate scores and filter reasons.",
	})
}

func (s *Server) handleListDecisions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := storage.SchedulerDecisions.List(r.Context(), s.store, q.Get("namespace"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.SchedulerDecision, 0, len(list))
	for _, d := range list {
		if wl := q.Get("workload"); wl != "" && d.Spec.Workload != wl {
			continue
		}
		if sch := q.Get("scheduled"); sch == "true" && !d.Spec.Scheduled {
			continue
		}
		if sch := q.Get("scheduled"); sch == "false" && d.Spec.Scheduled {
			continue
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Metadata.UpdatedAt.After(out[j].Metadata.UpdatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleGetDecision(w http.ResponseWriter, r *http.Request) {
	d, err := storage.SchedulerDecisions.Get(r.Context(), s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type explainResult struct {
	Workload     string              `json:"workload"`
	Namespace    string              `json:"namespace"`
	Allocation   string              `json:"allocation"`
	Replica      int32               `json:"replica"`
	Simulated    bool                `json:"simulated"`
	Scheduled    bool                `json:"scheduled"`
	Node         string              `json:"node,omitempty"`
	Reason       string              `json:"reason"`
	Strategy     string              `json:"strategy"`
	Candidates   []v1.ScoreBreakdown `json:"candidates"`
	DurationUsec int64               `json:"durationUsec"`
	Note         string              `json:"note,omitempty"`
}

// handleExplainScheduling returns a live, non-mutating scheduling explanation
// for the next pending replication of a workload (or a hypothetical next
// replica when nothing is pending).
func (s *Server) handleExplainScheduling(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ns := q.Get("namespace")
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	name := q.Get("workload")
	if name == "" {
		writeError(w, http.StatusBadRequest, "BadRequest", "the workload query parameter is required")
		return
	}
	ctx := r.Context()
	wl, err := storage.Workloads.Get(ctx, s.store, ns, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	allocs, err := storage.Allocations.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	var target *v1.Allocation
	simulated := false
	for _, a := range allocs {
		if a.Metadata.Namespace == ns && a.Spec.Workload == name && a.Status.Phase == v1.AllocPending && a.Spec.Node == "" {
			target = a
			break
		}
	}
	if target == nil {
		simulated = true
		slot := wl.Spec.Replicas
		target = &v1.Allocation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAllocation},
			Metadata: v1.ObjectMeta{Name: fmt.Sprintf("simulate-%s-%d", name, slot), Namespace: ns},
			Spec:     allocationSpecFromWorkload(wl, slot),
		}
		target.Status.Phase = v1.AllocPending
	}
	res := scheduler.Schedule(scheduler.Input{
		Now: time.Now(), Nodes: nodes, Allocations: allocs, Workload: wl, Allocation: target,
		PredictedDemand: s.intel.DemandForecast(ctx),
	})
	out := explainResult{
		Workload: wl.Metadata.Name, Namespace: ns, Allocation: target.Metadata.Name, Replica: target.Spec.Replica,
		Simulated: simulated, Scheduled: res.Scheduled, Node: res.Node, Reason: res.Reason, Strategy: res.Strategy,
		Candidates: res.Candidates, DurationUsec: res.Duration.Microseconds(),
	}
	if simulated {
		out.Note = "No pending allocation exists, so a hypothetical replica was evaluated. Nothing was scheduled."
	} else {
		out.Note = "This is a live evaluation of the pending allocation; the stored decision may differ if the scheduler has not run yet."
	}
	writeJSON(w, http.StatusOK, out)
}

func allocationSpecFromWorkload(wl *v1.Workload, slot int32) v1.AllocationSpec {
	return v1.AllocationSpec{
		Workload: wl.Metadata.Name, Replica: slot, Runtime: wl.Spec.Runtime, Image: wl.Spec.Image,
		Command: wl.Spec.Command, Args: wl.Spec.Args, Env: wl.Spec.Env, Resources: wl.Spec.Resources,
		RestartPolicy: wl.Spec.RestartPolicy, HealthCheck: wl.Spec.HealthCheck, Priority: wl.Spec.Priority, Cluster: wl.Spec.Cluster,
	}
}

type simulateRequest struct {
	Workload     *v1.Workload `json:"workload,omitempty"`
	Namespace    string       `json:"namespace,omitempty"`
	Name         string       `json:"name,omitempty"`
	Replicas     int          `json:"replicas,omitempty"`
	ExcludeNodes []string     `json:"excludeNodes,omitempty"`
}

type simulatePlacement struct {
	Replica    int32               `json:"replica"`
	Node       string              `json:"node,omitempty"`
	Scheduled  bool                `json:"scheduled"`
	Reason     string              `json:"reason"`
	Candidates []v1.ScoreBreakdown `json:"candidates,omitempty"`
}

// handleSimulateScheduling simulates placing additional replicas of a workload
// (existing or proposed) without changing cluster state.
func (s *Server) handleSimulateScheduling(w http.ResponseWriter, r *http.Request) {
	var req simulateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	var wl *v1.Workload
	existing := false
	if req.Workload != nil {
		wl = req.Workload
		if wl.Metadata.Namespace == "" {
			wl.Metadata.Namespace = req.Namespace
		}
		validation.DefaultWorkload(wl)
		if fe := validation.ValidateWorkload(wl); len(fe) > 0 {
			writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", "workload validation failed", fe)
			return
		}
	} else {
		ns := req.Namespace
		if ns == "" {
			ns = v1.DefaultNamespace
		}
		if req.Name == "" {
			writeError(w, http.StatusBadRequest, "BadRequest", "provide either a workload manifest or name of an existing workload")
			return
		}
		existingWl, err := storage.Workloads.Get(ctx, s.store, ns, req.Name)
		if err != nil {
			writeStorageError(w, err)
			return
		}
		wl = existingWl
		existing = true
	}
	n := req.Replicas
	if n <= 0 {
		n = 1
	}
	if n > 50 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSimulation", "replicas to simulate must be between 1 and 50")
		return
	}
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	excluded := map[string]bool{}
	for _, e := range req.ExcludeNodes {
		excluded[e] = true
	}
	kept := make([]*v1.Node, 0, len(nodes))
	for _, nd := range nodes {
		if !excluded[nd.Metadata.Name] {
			kept = append(kept, nd)
		}
	}
	nodes = kept
	allocs, err := storage.Allocations.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	// Working copies so later simulated placements see earlier ones.
	workAllocs := make([]*v1.Allocation, 0, len(allocs)+n)
	for _, a := range allocs {
		cp := *a
		workAllocs = append(workAllocs, &cp)
	}
	startSlot := int32(0)
	if existing {
		startSlot = wl.Spec.Replicas
	}
	predicted := s.intel.DemandForecast(ctx)
	placements := make([]simulatePlacement, 0, n)
	placed := 0
	start := time.Now()
	for i := 0; i < n; i++ {
		slot := startSlot + int32(i)
		sim := &v1.Allocation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAllocation},
			Metadata: v1.ObjectMeta{Name: fmt.Sprintf("sim-%s-%d", wl.Metadata.Name, slot), Namespace: wl.Metadata.Namespace},
			Spec:     allocationSpecFromWorkload(wl, slot),
		}
		sim.Status.Phase = v1.AllocPending
		res := scheduler.Schedule(scheduler.Input{Now: time.Now(), Nodes: nodes, Allocations: workAllocs, Workload: wl, Allocation: sim, PredictedDemand: predicted})
		p := simulatePlacement{Replica: slot, Node: res.Node, Scheduled: res.Scheduled, Reason: res.Reason, Candidates: res.Candidates}
		if res.Scheduled {
			placed++
			sim.Spec.Node = res.Node
			sim.Status.Phase = v1.AllocScheduled
			workAllocs = append(workAllocs, sim)
		}
		placements = append(placements, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workload":          wl.Metadata.Name,
		"namespace":         wl.Metadata.Namespace,
		"runtime":           wl.Spec.Runtime,
		"simulated":         true,
		"replicasRequested": n,
		"placed":            placed,
		"unscheduled":       n - placed,
		"placements":        placements,
		"excludedNodes":     req.ExcludeNodes,
		"durationUsec":      time.Since(start).Microseconds(),
		"note":              "Simulation only: no allocation or node state was changed.",
	})
}

// --- Intelligence ---

func (s *Server) recommendationCounts(r *http.Request) map[string]any {
	recs, err := storage.Recommendations.List(r.Context(), s.store, "")
	if err != nil {
		return nil
	}
	bySeverity := map[string]int{}
	byKind := map[string]int{}
	open := 0
	for _, rec := range recs {
		if rec.Status.State == "dismissed" {
			continue
		}
		open++
		bySeverity[rec.Spec.Severity]++
		byKind[rec.Spec.Kind]++
	}
	return map[string]any{"open": open, "bySeverity": bySeverity, "byKind": byKind}
}

func (s *Server) handleIntelligenceAssessment(w http.ResponseWriter, r *http.Request) {
	a := s.intel.Assessment(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"generatedAt":            a.GeneratedAt,
		"refreshIntervalSeconds": a.RefreshIntervalSeconds,
		"lastDurationMs":         a.LastDurationMs,
		"lastError":              a.LastError,
		"nodeForecasts":          a.NodeForecasts,
		"anomalies":              a.Anomalies,
		"fragmentation":          a.Fragmentation,
		"workloadDemand":         a.WorkloadDemand,
		"clusterForecast":        a.ClusterForecast,
		"recommendationCount":    a.Recommendations,
		"assessment":             a,
		"recommendations":        s.recommendationCounts(r),
		"disclaimer":             "All intelligence outputs are estimates from observed state. Forecasts are projections, anomaly detections are statistical signals and hypotheses are not confirmed causes.",
	})
}

func (s *Server) handleIntelligenceForecast(w http.ResponseWriter, r *http.Request) {
	a := s.intel.Assessment(r.Context())
	if node := r.URL.Query().Get("node"); node != "" {
		filtered := make([]intel.NodeForecast, 0, 1)
		for _, nf := range a.NodeForecasts {
			if nf.Node == node {
				filtered = append(filtered, nf)
			}
		}
		a.NodeForecasts = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generatedAt":     a.GeneratedAt,
		"nodeForecasts":   a.NodeForecasts,
		"clusterForecast": a.ClusterForecast,
		"workloadDemand":  a.WorkloadDemand,
		"method":          "Least-squares linear trend over recent agent samples (node: up to 120 samples over 6h; cluster: 30s buckets over 30m). Exhaustion ETA is reported only when R² >= 0.3 and the slope is positive.",
		"uncertainty":     "Forecasts are linear projections of recent samples, not confirmed future states. Bursts, workload changes and restarts change real usage.",
	})
}

func (s *Server) handleIntelligenceAnomalies(w http.ResponseWriter, r *http.Request) {
	a := s.intel.Assessment(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"generatedAt": a.GeneratedAt,
		"items":       a.Anomalies,
		"method":      "Robust z-score (median and median absolute deviation) of the latest sample against its own recent history. Threshold: |z| >= 4 and a minimum absolute change of 10 percentage points (nodes) or 50m CPU (allocations).",
		"uncertainty": "An anomaly is a statistical deviation, not a diagnosis. Legitimate bursts also trigger it.",
	})
}

func (s *Server) handleIntelligenceFragmentation(w http.ResponseWriter, r *http.Request) {
	rep, err := s.intel.Fragmentation(r.Context())
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"report":      rep,
		"method":      "For each ready node, free capacity is allocatable minus active requests. Free CPU is stranded when free memory cannot hold the reference unit, and vice versa.",
		"uncertainty": "Fragmentation is measured against the reference unit in the report; different workload sizes give different results.",
	})
}

func (s *Server) handleIntelligenceRisk(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ns := q.Get("namespace")
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	name := q.Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "BadRequest", "the name query parameter is required")
		return
	}
	report, err := s.intel.Risk(r.Context(), ns, name)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NotFound", "workload not found")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleIntelligenceRiskProposed(w http.ResponseWriter, r *http.Request) {
	wl, err := decodeWorkload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	validation.DefaultWorkload(wl)
	if fe := validation.ValidateWorkload(wl); len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", "workload validation failed", fe)
		return
	}
	report, err := s.intel.ProposedRisk(r.Context(), wl)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleIntelligenceIncidents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ns := q.Get("namespace")
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	name := q.Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "BadRequest", "the name query parameter is required")
		return
	}
	sum, err := s.intel.Incident(r.Context(), ns, name)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NotFound", "workload not found")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleIntelligenceTwin(w http.ResponseWriter, r *http.Request) {
	var req intel.TwinRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if len(req.Changes) > 50 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSimulation", "at most 50 changes per simulation are allowed")
		return
	}
	res, err := s.intel.Twin(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSimulation", err.Error())
		return
	}
	setAudit(r, "", "", fmt.Sprintf("digital twin simulation with %d change(s); nothing applied", len(req.Changes)))
	writeJSON(w, http.StatusOK, res)
}

// --- Recommendations ---

func severityRank(s string) int {
	switch s {
	case v1.SeverityCritical:
		return 3
	case v1.SeverityWarning:
		return 2
	}
	return 1
}

func (s *Server) handleListRecommendations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := storage.Recommendations.List(r.Context(), s.store, q.Get("namespace"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.Recommendation, 0, len(list))
	for _, rec := range list {
		if k := q.Get("kind"); k != "" && rec.Spec.Kind != k {
			continue
		}
		if sv := q.Get("severity"); sv != "" && rec.Spec.Severity != sv {
			continue
		}
		if st := q.Get("state"); st != "" {
			if st == "open" && rec.Status.State == "dismissed" {
				continue
			}
			if st != "open" && rec.Status.State != st {
				continue
			}
		}
		if rk := q.Get("resourceKind"); rk != "" && rec.Spec.ResourceKind != rk {
			continue
		}
		if rn := q.Get("resourceName"); rn != "" && rec.Spec.ResourceName != rn {
			continue
		}
		out = append(out, rec)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := severityRank(out[i].Spec.Severity), severityRank(out[j].Spec.Severity)
		if ri != rj {
			return ri > rj
		}
		if !out[i].Status.LastRefreshed.Equal(out[j].Status.LastRefreshed) {
			return out[i].Status.LastRefreshed.After(out[j].Status.LastRefreshed)
		}
		return out[i].Metadata.Name < out[j].Metadata.Name
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"items": out,
		"note":  "Every recommendation records what was observed, the decision, its rationale, supporting evidence, confidence, remaining uncertainty and the expected outcome. Predictions are not confirmed facts.",
	})
}

func (s *Server) handleGetRecommendation(w http.ResponseWriter, r *http.Request) {
	rec, err := storage.Recommendations.Get(r.Context(), s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

type dismissRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (s *Server) handleDismissRecommendation(w http.ResponseWriter, r *http.Request) {
	var req dismissRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	rec, err := storage.Recommendations.Get(ctx, s.store, ns, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if rec.Status.State == "dismissed" {
		writeJSON(w, http.StatusOK, rec)
		return
	}
	now := time.Now().UTC()
	rec.Status.State = "dismissed"
	rec.Status.DismissedBy = principalFrom(r).Name
	rec.Status.DismissedAt = &now
	rec.Status.DismissReason = strings.TrimSpace(req.Reason)
	if err := storage.Recommendations.Update(ctx, s.store, rec); err != nil {
		writeStorageError(w, err)
		return
	}
	msg := fmt.Sprintf("recommendation dismissed by %s", principalFrom(r).Name)
	if rec.Status.DismissReason != "" {
		msg += ": " + rec.Status.DismissReason
	}
	setAudit(r, ns, name, msg)
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "RecommendationDismissed", Severity: v1.SeverityInfo, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("%s (%s)", rec.Spec.Title, msg), Kind: v1.KindRecommendation, Namespace: ns, Name: name})
	writeJSON(w, http.StatusOK, rec)
}
