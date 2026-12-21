// Package intel wires Bowline's analytics library to the cluster state. It
// runs a periodic assessment, persists explainable recommendations and
// supplies forecasts to the scheduler (predictive reservation) and the API
// (risk, incidents, forecasts, digital twin).
package intel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/intelligence"
)

// Engine is the infrastructure intelligence subsystem.
type Engine struct {
	store *storage.Store
	bus   *eventbus.Bus
	log   *slog.Logger
	now   func() time.Time

	// Interval is the assessment period.
	Interval time.Duration

	mu           sync.RWMutex
	assessment   Assessment
	lastDemand   map[string]v1.ResourceList
	lastRefresh  time.Time
	lastDuration time.Duration
	lastError    string
}

// Assessment is the latest computed intelligence snapshot.
type Assessment struct {
	GeneratedAt            time.Time            `json:"generatedAt"`
	RefreshIntervalSeconds float64              `json:"refreshIntervalSeconds"`
	LastDurationMs         float64              `json:"lastDurationMs"`
	LastError              string               `json:"lastError,omitempty"`
	NodeForecasts          []NodeForecast       `json:"nodeForecasts"`
	Anomalies              []Anomaly            `json:"anomalies"`
	Fragmentation          FragmentationSummary `json:"fragmentation"`
	WorkloadDemand         []WorkloadDemand     `json:"workloadDemand"`
	ClusterForecast        ClusterForecast      `json:"clusterForecast"`
	Recommendations        int                  `json:"recommendationCount"`
}

// TrendSummary summarizes a fitted trend.
type TrendSummary struct {
	SlopePerSample float64 `json:"slopePerSample"`
	PerMinute      float64 `json:"perMinute"`
	R2             float64 `json:"r2"`
	Samples        int     `json:"samples"`
}

// NodeForecast is the forecast for one node.
type NodeForecast struct {
	Node                string       `json:"node"`
	Samples             int          `json:"samples"`
	SampleIntervalSec   float64      `json:"sampleIntervalSeconds"`
	CPUPercentNow       float64      `json:"cpuPercentNow"`
	MemoryPercentNow    float64      `json:"memoryPercentNow"`
	CPUTrend            TrendSummary `json:"cpuTrend"`
	MemoryTrend         TrendSummary `json:"memoryTrend"`
	CPUExhaustionETA    *int64       `json:"cpuExhaustionEtaSeconds,omitempty"`
	MemoryExhaustionETA *int64       `json:"memoryExhaustionEtaSeconds,omitempty"`
	Confidence          float64      `json:"confidence"`
	Note                string       `json:"note,omitempty"`
}

// Anomaly is one detected metric anomaly.
type Anomaly struct {
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Namespace string    `json:"namespace,omitempty"`
	Metric    string    `json:"metric"`
	Value     float64   `json:"value"`
	Median    float64   `json:"median"`
	ZScore    float64   `json:"zScore"`
	Timestamp time.Time `json:"timestamp"`
	Detail    string    `json:"detail"`
}

// WorkloadDemand is the forecast per-replica demand of a workload.
type WorkloadDemand struct {
	Namespace           string  `json:"namespace"`
	Workload            string  `json:"workload"`
	RequestCPUMilli     int64   `json:"requestCpuMilli"`
	RequestMemoryBytes  int64   `json:"requestMemoryBytes"`
	ForecastCPUMilli    int64   `json:"forecastCpuMilli"`
	ForecastMemoryBytes int64   `json:"forecastMemoryBytes"`
	Samples             int     `json:"samples"`
	Confidence          float64 `json:"confidence"`
}

// ClusterForecast is the aggregate capacity forecast.
type ClusterForecast struct {
	Samples             int     `json:"samples"`
	CPUPercentNow       float64 `json:"cpuPercentNow"`
	MemoryPercentNow    float64 `json:"memoryPercentNow"`
	CPUExhaustionETA    *int64  `json:"cpuExhaustionEtaSeconds,omitempty"`
	MemoryExhaustionETA *int64  `json:"memoryExhaustionEtaSeconds,omitempty"`
	Confidence          float64 `json:"confidence"`
	Note                string  `json:"note,omitempty"`
}

// FragmentationSummary is a condensed fragmentation view.
type FragmentationSummary struct {
	Unit                  v1.ResourceList `json:"unit"`
	ReadyNodes            int             `json:"readyNodes"`
	TotalFreeCPU          int64           `json:"totalFreeCpuMilli"`
	TotalFreeMemory       int64           `json:"totalFreeMemoryBytes"`
	StrandedCPU           int64           `json:"strandedCpuMilli"`
	StrandedMemory        int64           `json:"strandedMemoryBytes"`
	StrandedCPUPercent    float64         `json:"strandedCpuPercent"`
	StrandedMemoryPercent float64         `json:"strandedMemoryPercent"`
	FragmentedNodes       int             `json:"fragmentedNodes"`
	UnderutilizedNodes    int             `json:"underutilizedNodes"`
	IdleNodesWithCapacity int             `json:"idleNodesWithCapacity"`
}

// New creates an intelligence engine.
func New(store *storage.Store, bus *eventbus.Bus, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		store:      store,
		bus:        bus,
		log:        logger,
		now:        time.Now,
		Interval:   10 * time.Second,
		lastDemand: map[string]v1.ResourceList{},
	}
}

// Run refreshes the assessment every Interval until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	e.refreshLogged(ctx)
	ticker := time.NewTicker(e.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.refreshLogged(ctx)
		}
	}
}

func (e *Engine) refreshLogged(ctx context.Context) {
	start := time.Now()
	err := e.Refresh(ctx)
	e.mu.Lock()
	e.lastDuration = time.Since(start)
	if err != nil {
		e.lastError = err.Error()
	} else {
		e.lastError = ""
	}
	e.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		e.log.Warn("intelligence refresh failed", "error", err)
	}
}

// DemandForecast returns the latest per-replica demand forecast keyed by
// "namespace/workload" for predictive scheduling.
func (e *Engine) DemandForecast(ctx context.Context) map[string]v1.ResourceList {
	e.mu.RLock()
	out := make(map[string]v1.ResourceList, len(e.lastDemand))
	for k, v := range e.lastDemand {
		out[k] = v
	}
	e.mu.RUnlock()
	return out
}

// Assessment returns the latest assessment snapshot.
func (e *Engine) Assessment(ctx context.Context) Assessment {
	e.mu.RLock()
	a := e.assessment
	e.mu.RUnlock()
	a.RefreshIntervalSeconds = e.Interval.Seconds()
	a.LastDurationMs = float64(e.lastDuration.Microseconds()) / 1000.0
	a.LastError = e.lastError
	if a.NodeForecasts == nil {
		a.NodeForecasts = []NodeForecast{}
	}
	if a.Anomalies == nil {
		a.Anomalies = []Anomaly{}
	}
	if a.WorkloadDemand == nil {
		a.WorkloadDemand = []WorkloadDemand{}
	}
	if a.GeneratedAt.IsZero() {
		// Not refreshed yet: compute a live view without persisting.
		_ = e.Refresh(ctx)
		e.mu.RLock()
		a = e.assessment
		e.mu.RUnlock()
		a.RefreshIntervalSeconds = e.Interval.Seconds()
	}
	return a
}

func nodeSampleInterval(samples []v1.MetricSample) float64 {
	if len(samples) < 2 {
		return 0
	}
	total := samples[len(samples)-1].Timestamp.Sub(samples[0].Timestamp).Seconds()
	if total <= 0 {
		return 0
	}
	return total / float64(len(samples)-1)
}

func toTrendSummary(t intelligence.Trend, intervalSec float64) TrendSummary {
	perMin := 0.0
	if intervalSec > 0 {
		perMin = t.Slope * 60 / intervalSec
	}
	return TrendSummary{SlopePerSample: t.Slope, PerMinute: perMin, R2: t.R2, Samples: t.N}
}

func fullPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10) / 10
}

func humanBytes(b int64) string {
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

func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	if d < time.Hour {
		return fmt.Sprintf("%.0fm", d.Minutes())
	}
	return fmt.Sprintf("%.1fh", d.Hours())
}

type recCandidate struct {
	key  string // deterministic identity for the recommendation name
	ns   string
	spec v1.RecommendationSpec
}

func recName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "rec-" + hex.EncodeToString(sum[:])[:10]
}

func signature(spec v1.RecommendationSpec) string {
	var b strings.Builder
	b.WriteString(spec.Kind + "|" + spec.Severity + "|" + spec.Observed + "|" + spec.Decision + "|")
	for _, ev := range spec.Evidence {
		b.WriteString(ev.Source + ":" + ev.Metric + ":" + ev.Value + ";")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

// Refresh recomputes forecasts, anomalies, risk and recommendations.
func (e *Engine) Refresh(ctx context.Context) error {
	now := e.now()
	nodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	workloads, err := storage.Workloads.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	allocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	events, err := e.store.ListEvents(ctx, storage.EventFilter{Limit: 500, Since: now.Add(-24 * time.Hour)})
	if err != nil {
		return err
	}

	assessment := Assessment{GeneratedAt: now, NodeForecasts: []NodeForecast{}, Anomalies: []Anomaly{}, WorkloadDemand: []WorkloadDemand{}}
	var candidates []recCandidate
	add := func(key, ns string, spec v1.RecommendationSpec) {
		spec.EvidenceSignature = signature(spec)
		if spec.ResourceNamespace == "" {
			spec.ResourceNamespace = ns
		}
		candidates = append(candidates, recCandidate{key: key, ns: ns, spec: spec})
	}

	// --- Node forecasts and node anomalies ---
	for _, n := range nodes {
		samples, err := e.store.ListSamples(ctx, storage.SampleFilter{Kind: "node", Name: n.Metadata.Name, Since: now.Add(-6 * time.Hour), Limit: 120})
		if err != nil {
			return err
		}
		interval := nodeSampleInterval(samples)
		nf := NodeForecast{Node: n.Metadata.Name, Samples: len(samples), SampleIntervalSec: round2(interval), CPUPercentNow: n.Status.Usage.CPUPercent, MemoryPercentNow: n.Status.Usage.MemoryPercent}
		if len(samples) < 5 {
			nf.Note = "not enough usage samples yet for forecasting"
			assessment.NodeForecasts = append(assessment.NodeForecasts, nf)
		} else {
			cpu := make([]float64, 0, len(samples))
			mem := make([]float64, 0, len(samples))
			for _, s := range samples {
				cpu = append(cpu, s.CPUPercent)
				mem = append(mem, s.MemoryPercent)
			}
			cpuTrend := intelligence.LinearTrend(cpu)
			memTrend := intelligence.LinearTrend(mem)
			intervalDur := time.Duration(interval * float64(time.Second))
			nf.CPUTrend = toTrendSummary(cpuTrend, interval)
			nf.MemoryTrend = toTrendSummary(memTrend, interval)
			nf.Confidence = intelligence.ConfidenceFromTrend(cpuTrend)
			if intervalDur > 0 {
				if eta, ok := intelligence.SecondsToThreshold(cpu, intervalDur, 90); ok && n.Status.Phase == v1.NodeReady {
					secs := int64(eta.Seconds())
					nf.CPUExhaustionETA = &secs
					sev := v1.SeverityWarning
					if eta <= 10*time.Minute || cpu[len(cpu)-1] >= 90 {
						sev = v1.SeverityCritical
					}
					title := fmt.Sprintf("Node %s CPU may reach 90%% in about %s", n.Metadata.Name, humanDuration(eta))
					if eta == 0 {
						title = fmt.Sprintf("Node %s CPU is at or above 90%%", n.Metadata.Name)
					}
					add("forecast:node:"+n.Metadata.Name+":cpu", v1.DefaultNamespace, v1.RecommendationSpec{
						Kind: v1.RecForecast, Severity: sev, Title: title,
						Summary:      fmt.Sprintf("Linear forecast of node %s CPU usage predicts 90%% within %s.", n.Metadata.Name, humanDuration(eta)),
						ResourceKind: v1.KindNode, ResourceName: n.Metadata.Name,
						Observed:  fmt.Sprintf("CPU usage %.1f%%, rising %.2f%% per minute over %d samples (R²=%.2f)", cpu[len(cpu)-1], nf.CPUTrend.PerMinute, len(cpu), cpuTrend.R2),
						Decision:  "Avoid placing new CPU-heavy workloads on this node and plan additional capacity or reduce load.",
						Rationale: "A rising linear trend with an acceptable fit projects the 90% level within the forecast horizon.",
						Evidence: []v1.Evidence{
							{Source: "node-samples", Metric: "cpuPercent", Value: fmt.Sprintf("%.1f%%", cpu[len(cpu)-1]), Detail: "latest reported CPU usage"},
							{Source: "forecast", Metric: "slopePerMinute", Value: fmt.Sprintf("%.2f%%/min", nf.CPUTrend.PerMinute), Detail: fmt.Sprintf("linear fit over %d samples, R²=%.2f", len(cpu), cpuTrend.R2)},
							{Source: "forecast", Metric: "eta", Value: humanDuration(eta), Detail: "estimated time to 90% CPU"},
						},
						Confidence:      intelligence.ConfidenceFromTrend(cpuTrend),
						Uncertainty:     "This is a projection from a linear fit of recent samples, not a confirmed future state. Workload changes, bursting and restarts can change the trend.",
						ExpectedOutcome: fmt.Sprintf("Without changes, node CPU usage is expected to approach 90%% in about %s.", humanDuration(eta)),
					})
				}
				if eta, ok := intelligence.SecondsToThreshold(mem, intervalDur, 90); ok && n.Status.Phase == v1.NodeReady {
					secs := int64(eta.Seconds())
					nf.MemoryExhaustionETA = &secs
					sev := v1.SeverityWarning
					if eta <= 10*time.Minute || mem[len(mem)-1] >= 90 {
						sev = v1.SeverityCritical
					}
					title := fmt.Sprintf("Node %s memory may reach 90%% in about %s", n.Metadata.Name, humanDuration(eta))
					if eta == 0 {
						title = fmt.Sprintf("Node %s memory is at or above 90%%", n.Metadata.Name)
					}
					add("forecast:node:"+n.Metadata.Name+":memory", v1.DefaultNamespace, v1.RecommendationSpec{
						Kind: v1.RecForecast, Severity: sev, Title: title,
						Summary:      fmt.Sprintf("Linear forecast of node %s memory usage predicts 90%% within %s.", n.Metadata.Name, humanDuration(eta)),
						ResourceKind: v1.KindNode, ResourceName: n.Metadata.Name,
						Observed:  fmt.Sprintf("Memory usage %.1f%%, rising %.2f%% per minute over %d samples (R²=%.2f)", mem[len(mem)-1], nf.MemoryTrend.PerMinute, len(mem), memTrend.R2),
						Decision:  "Avoid placing memory-heavy workloads on this node and plan capacity or reduce memory use.",
						Rationale: "A rising linear trend with an acceptable fit projects the 90% level within the forecast horizon.",
						Evidence: []v1.Evidence{
							{Source: "node-samples", Metric: "memoryPercent", Value: fmt.Sprintf("%.1f%%", mem[len(mem)-1]), Detail: "latest reported memory usage"},
							{Source: "forecast", Metric: "slopePerMinute", Value: fmt.Sprintf("%.2f%%/min", nf.MemoryTrend.PerMinute), Detail: fmt.Sprintf("linear fit over %d samples, R²=%.2f", len(mem), memTrend.R2)},
							{Source: "forecast", Metric: "eta", Value: humanDuration(eta), Detail: "estimated time to 90% memory"},
						},
						Confidence:      intelligence.ConfidenceFromTrend(memTrend),
						Uncertainty:     "This is a projection from a linear fit of recent samples, not a confirmed future state. Memory can be reclaimed or grow in steps.",
						ExpectedOutcome: fmt.Sprintf("Without changes, node memory usage is expected to approach 90%% in about %s.", humanDuration(eta)),
					})
				}
			}
			// Anomaly: latest sample vs history.
			if len(cpu) >= 8 {
				hist := cpu[:len(cpu)-1]
				z := intelligence.RobustZ(hist, cpu[len(cpu)-1])
				if math.Abs(z) >= 4 && math.Abs(cpu[len(cpu)-1]-intelligence.Median(hist)) >= 10 {
					med := intelligence.Median(hist)
					an := Anomaly{Kind: v1.KindNode, Name: n.Metadata.Name, Metric: "cpuPercent", Value: round1(cpu[len(cpu)-1]), Median: round1(med), ZScore: round2(z), Timestamp: samples[len(samples)-1].Timestamp,
						Detail: fmt.Sprintf("latest CPU usage %.1f%% differs from the median %.1f%% of the previous %d samples (robust z-score %.1f)", cpu[len(cpu)-1], med, len(hist), z)}
					assessment.Anomalies = append(assessment.Anomalies, an)
					sev := v1.SeverityWarning
					if z > 0 {
						sev = v1.SeverityCritical
					}
					add("anomaly:node:"+n.Metadata.Name+":cpu", v1.DefaultNamespace, v1.RecommendationSpec{
						Kind: v1.RecAnomaly, Severity: sev, Title: fmt.Sprintf("Anomalous CPU usage on node %s", n.Metadata.Name),
						Summary: an.Detail, ResourceKind: v1.KindNode, ResourceName: n.Metadata.Name,
						Observed:  an.Detail,
						Decision:  "Investigate what changed on the node or in its workloads before placing more load on it.",
						Rationale: "The latest sample deviates strongly from the recent distribution (robust z-score threshold 4).",
						Evidence: []v1.Evidence{
							{Source: "node-samples", Metric: "cpuPercent", Value: fmt.Sprintf("%.1f%%", cpu[len(cpu)-1]), Detail: "latest sample"},
							{Source: "node-samples", Metric: "medianCpuPercent", Value: fmt.Sprintf("%.1f%%", med), Detail: fmt.Sprintf("median of previous %d samples", len(hist))},
							{Source: "anomaly", Metric: "robustZScore", Value: fmt.Sprintf("%.1f", z)},
						},
						Confidence:      0.8,
						Uncertainty:     "An anomaly is a statistical deviation, not a diagnosis. One unusual sample can come from a legitimate workload burst.",
						ExpectedOutcome: "Reviewing recent events and workload changes on the node should identify the cause.",
					})
				}
				histMem := mem[:len(mem)-1]
				zm := intelligence.RobustZ(histMem, mem[len(mem)-1])
				if math.Abs(zm) >= 4 && math.Abs(mem[len(mem)-1]-intelligence.Median(histMem)) >= 10 {
					med := intelligence.Median(histMem)
					an := Anomaly{Kind: v1.KindNode, Name: n.Metadata.Name, Metric: "memoryPercent", Value: round1(mem[len(mem)-1]), Median: round1(med), ZScore: round2(zm), Timestamp: samples[len(samples)-1].Timestamp,
						Detail: fmt.Sprintf("latest memory usage %.1f%% differs from the median %.1f%% of the previous %d samples (robust z-score %.1f)", mem[len(mem)-1], med, len(histMem), zm)}
					assessment.Anomalies = append(assessment.Anomalies, an)
					add("anomaly:node:"+n.Metadata.Name+":memory", v1.DefaultNamespace, v1.RecommendationSpec{
						Kind: v1.RecAnomaly, Severity: v1.SeverityWarning, Title: fmt.Sprintf("Anomalous memory usage on node %s", n.Metadata.Name),
						Summary: an.Detail, ResourceKind: v1.KindNode, ResourceName: n.Metadata.Name,
						Observed:  an.Detail,
						Decision:  "Check for a growing workload or a memory leak on the node.",
						Rationale: "The latest sample deviates strongly from the recent distribution (robust z-score threshold 4).",
						Evidence: []v1.Evidence{
							{Source: "node-samples", Metric: "memoryPercent", Value: fmt.Sprintf("%.1f%%", mem[len(mem)-1]), Detail: "latest sample"},
							{Source: "node-samples", Metric: "medianMemoryPercent", Value: fmt.Sprintf("%.1f%%", med), Detail: fmt.Sprintf("median of previous %d samples", len(histMem))},
							{Source: "anomaly", Metric: "robustZScore", Value: fmt.Sprintf("%.1f", zm)},
						},
						Confidence:      0.8,
						Uncertainty:     "An anomaly is a statistical deviation, not a diagnosis.",
						ExpectedOutcome: "Comparing the 66 latest samples with workload changes should show whether the rise is expected.",
					})
				}
			}
			assessment.NodeForecasts = append(assessment.NodeForecasts, nf)
		}

		// Node health: not ready.
		if n.Status.Phase != v1.NodeReady {
			lastBeat := n.Status.HeartbeatAt
			if lastBeat.IsZero() {
				lastBeat = n.Status.RegisteredAt
			}
			age := now.Sub(lastBeat).Round(time.Second)
			add("health:node:"+n.Metadata.Name, v1.DefaultNamespace, v1.RecommendationSpec{
				Kind: v1.RecHealth, Severity: v1.SeverityCritical,
				Title:        fmt.Sprintf("Node %s is not ready", n.Metadata.Name),
				Summary:      fmt.Sprintf("Node %s has phase %s. Last agent heartbeat was %s ago.", n.Metadata.Name, n.Status.Phase, age),
				ResourceKind: v1.KindNode, ResourceName: n.Metadata.Name,
				Observed:  fmt.Sprintf("node phase %s; last heartbeat %s ago; %d active allocations", n.Status.Phase, age, n.Status.AllocCount),
				Decision:  "Check that the bowline-agent process is running and can reach the API server. Allocation recovery is handled by controllers.",
				Rationale: "The node health controller marks a node NotReady when heartbeats stop; allocations on it are declared Lost and restarted per restart policy.",
				Evidence: []v1.Evidence{
					{Source: "node", Metric: "phase", Value: n.Status.Phase},
					{Source: "node", Metric: "heartbeatAgeSeconds", Value: fmt.Sprintf("%.0f", age.Seconds())},
					{Source: "node", Metric: "message", Value: n.Status.Message},
				},
				Confidence:      0.95,
				Uncertainty:     "The reason the agent stopped (process crash, network partition, host failure) is not known from control-plane data.",
				ExpectedOutcome: "If the agent reconnects, the node returns to Ready and pending allocations are scheduled again.",
			})
		}
	}

	// --- Allocation samples: anomalies and workload demand ---
	allocSamples, err := e.store.ListSamples(ctx, storage.SampleFilter{Kind: "allocation", Since: now.Add(-30 * time.Minute), Limit: 5000})
	if err != nil {
		return err
	}
	samplesByAlloc := map[string][]v1.MetricSample{}
	allocByKey := map[string]*v1.Allocation{}
	for _, a := range allocs {
		allocByKey[a.Metadata.Namespace+"/"+a.Metadata.Name] = a
	}
	for _, s := range allocSamples {
		key := s.Namespace + "/" + s.Name
		samplesByAlloc[key] = append(samplesByAlloc[key], s)
		// Latest sample vs history.
		list := samplesByAlloc[key]
		if len(list) >= 8 {
			cpu := make([]float64, 0, len(list))
			for _, x := range list {
				cpu = append(cpu, float64(x.CPUUsedMilli))
			}
			latest := cpu[len(cpu)-1]
			z := intelligence.RobustZ(cpu[:len(cpu)-1], latest)
			if math.Abs(z) >= 4 && latest >= 50 && math.Abs(latest-intelligence.Median(cpu[:len(cpu)-1])) >= 50 {
				med := intelligence.Median(cpu[:len(cpu)-1])
				a := allocByKey[key]
				wlName := s.Name
				if a != nil {
					wlName = a.Spec.Workload
				}
				an := Anomaly{Kind: v1.KindAllocation, Name: s.Name, Namespace: s.Namespace, Metric: "cpuUsedMilli", Value: latest, Median: round1(med), ZScore: round2(z), Timestamp: s.Timestamp,
					Detail: fmt.Sprintf("allocation %s CPU usage %.0fm differs from its recent median %.0fm (robust z-score %.1f)", s.Name, latest, med, z)}
				assessment.Anomalies = append(assessment.Anomalies, an)
				add("anomaly:allocation:"+s.Namespace+"/"+s.Name, s.Namespace, v1.RecommendationSpec{
					Kind: v1.RecAnomaly, Severity: v1.SeverityWarning, Title: fmt.Sprintf("Anomalous CPU usage in %s (workload %s)", s.Name, wlName),
					Summary: an.Detail, ResourceKind: v1.KindAllocation, ResourceNamespace: s.Namespace, ResourceName: s.Name,
					Observed:  an.Detail,
					Decision:  "Inspect the allocation logs and recent task changes; the workload may be processing a burst or stuck in a loop.",
					Rationale: "The latest CPU sample deviates from the allocation's own recent distribution (robust z-score threshold 4).",
					Evidence: []v1.Evidence{
						{Source: "allocation-samples", Metric: "cpuUsedMilli", Value: fmt.Sprintf("%.0f", latest)},
						{Source: "allocation-samples", Metric: "medianCpuMilli", Value: fmt.Sprintf("%.0f", med), Detail: fmt.Sprintf("median of previous %d samples", len(list)-1)},
						{Source: "anomaly", Metric: "robustZScore", Value: fmt.Sprintf("%.1f", z)},
					},
					Confidence:      0.75,
					Uncertainty:     "A burst can be normal workload behavior. This signal alone does not show whether it is a fault.",
					ExpectedOutcome: "Logs and recent events for the workload should explain the change in CPU use.",
				})
			}
		}
	}

	// Workload demand forecast: per-replica p95 CPU and memory, raised by 10%.
	demand := map[string]v1.ResourceList{}
	type wlAgg struct {
		cpu []float64
		mem []float64
	}
	agg := map[string]*wlAgg{}
	wlByKey := map[string]*v1.Workload{}
	for _, w := range workloads {
		wlByKey[w.Metadata.Namespace+"/"+w.Metadata.Name] = w
	}
	for key, list := range samplesByAlloc {
		a := allocByKey[key]
		if a == nil || len(list) == 0 {
			continue
		}
		if a.Status.Phase != v1.AllocRunning && a.Status.Phase != v1.AllocStarting {
			continue
		}
		wkey := a.Metadata.Namespace + "/" + a.Spec.Workload
		ag := agg[wkey]
		if ag == nil {
			ag = &wlAgg{}
			agg[wkey] = ag
		}
		for _, s := range list {
			ag.cpu = append(ag.cpu, float64(s.CPUUsedMilli))
			ag.mem = append(ag.mem, float64(s.MemoryUsedBytes))
		}
	}
	demandKeys := make([]string, 0, len(agg))
	for k := range agg {
		demandKeys = append(demandKeys, k)
	}
	sort.Strings(demandKeys)
	for _, wkey := range demandKeys {
		w := wlByKey[wkey]
		if w == nil {
			continue
		}
		ag := agg[wkey]
		if len(ag.cpu) < 5 {
			continue
		}
		cpuP95 := int64(math.Ceil(intelligence.Percentile(ag.cpu, 0.95) * 1.1))
		memP95 := int64(math.Ceil(intelligence.Percentile(ag.mem, 0.95) * 1.1))
		wantCPU, wantMem := w.Spec.Resources.Requests.CPU, w.Spec.Resources.Requests.Memory
		wd := WorkloadDemand{
			Namespace: w.Metadata.Namespace, Workload: w.Metadata.Name,
			RequestCPUMilli: wantCPU, RequestMemoryBytes: wantMem,
			ForecastCPUMilli: cpuP95, ForecastMemoryBytes: memP95,
			Samples: len(ag.cpu), Confidence: 0.7,
		}
		assessment.WorkloadDemand = append(assessment.WorkloadDemand, wd)
		// Only a forecast above the declared request triggers predictive
		// reservation.
		res := v1.ResourceList{}
		if cpuP95 > wantCPU {
			res.CPU = cpuP95
		}
		if memP95 > wantMem {
			res.Memory = memP95
		}
		if !res.IsZero() {
			demand[wkey] = res
		}
	}

	// --- Fragmentation and utilization ---
	frag := intelligence.AnalyzeFragmentation(nodes, allocs, intelligence.DefaultUnit)
	assessment.Fragmentation = FragmentationSummary{
		Unit: frag.Unit, ReadyNodes: frag.ReadyNodes,
		TotalFreeCPU: frag.TotalFreeCPU, TotalFreeMemory: frag.TotalFreeMemory,
		StrandedCPU: frag.StrandedCPU, StrandedMemory: frag.StrandedMemory,
		StrandedCPUPercent: frag.StrandedCPUPercent, StrandedMemoryPercent: frag.StrandedMemoryPercent,
		FragmentedNodes: frag.FragmentedNodes, UnderutilizedNodes: frag.UnderutilizedNodes,
		IdleNodesWithCapacity: frag.IdleNodesWithCapacity,
	}
	if frag.FragmentedNodes > 0 && (frag.StrandedCPUPercent >= 20 || frag.StrandedMemoryPercent >= 20) {
		sev := v1.SeverityInfo
		if frag.StrandedCPUPercent >= 40 || frag.StrandedMemoryPercent >= 40 {
			sev = v1.SeverityWarning
		}
		var ev []v1.Evidence
		for _, nf := range frag.Nodes {
			if !nf.Fragmented {
				continue
			}
			ev = append(ev, v1.Evidence{Source: "fragmentation", Metric: nf.Node,
				Value:  fmt.Sprintf("cpuStranded=%dm memoryStranded=%s", nf.CPUStrandedMilli, humanBytes(nf.MemoryStrandedBytes)),
				Detail: fmt.Sprintf("free cpu=%dm memory=%s", nf.Free.CPU, humanBytes(nf.Free.Memory))})
		}
		ev = append(ev, v1.Evidence{Source: "fragmentation", Metric: "unit", Value: fmt.Sprintf("%dm CPU / %s memory", frag.Unit.CPU, humanBytes(frag.Unit.Memory))})
		add("optimization:fragmentation", v1.DefaultNamespace, v1.RecommendationSpec{
			Kind: v1.RecOptimization, Severity: sev,
			Title:        fmt.Sprintf("%d node(s) have fragmented free capacity", frag.FragmentedNodes),
			Summary:      fmt.Sprintf("Up to %.0f%% of free CPU and %.0f%% of free memory cannot hold a reference unit (%dm CPU, %s memory).", frag.StrandedCPUPercent, frag.StrandedMemoryPercent, frag.Unit.CPU, humanBytes(frag.Unit.Memory)),
			ResourceKind: "Cluster", ResourceName: v1.DefaultCluster,
			Observed:        fmt.Sprintf("%d of %d ready nodes are fragmented; stranded CPU %dm (%.0f%% of free CPU), stranded memory %s (%.0f%% of free memory)", frag.FragmentedNodes, frag.ReadyNodes, frag.StrandedCPU, frag.StrandedCPUPercent, humanBytes(frag.StrandedMemory), frag.StrandedMemoryPercent),
			Decision:        "Consider the binpack scheduling strategy for batch workloads or add smaller workloads that fit the remaining gaps.",
			Rationale:       "A node is fragmented when one resource is too small to fit the reference unit even though the other resource is free. Those resources cannot be used by typical new replicas.",
			Evidence:        ev,
			Confidence:      0.85,
			Uncertainty:     "Fragmentation depends on the chosen reference unit. Your workloads may need smaller or larger units than the reference.",
			ExpectedOutcome: "Packing smaller workloads into fragmented nodes increases usable capacity without adding hardware.",
		})
	}
	if frag.UnderutilizedNodes > 0 {
		add("optimization:underutilized", v1.DefaultNamespace, v1.RecommendationSpec{
			Kind: v1.RecOptimization, Severity: v1.SeverityInfo,
			Title:        fmt.Sprintf("%d node(s) report low resource usage", frag.UnderutilizedNodes),
			Summary:      "Nodes with running workloads report under 20% CPU and under 30% memory usage.",
			ResourceKind: "Cluster", ResourceName: v1.DefaultCluster,
			Observed:        fmt.Sprintf("%d nodes with active allocations report CPU<20%% and memory<30%%", frag.UnderutilizedNodes),
			Decision:        "Use the balanced scheduler (default) to spread replicas, or use binpack for batch workloads so busy nodes fill up before idle nodes are used.",
			Rationale:       "Low usage on nodes that already host allocations means replicas are spread over more nodes than needed for their actual load.",
			Evidence:        []v1.Evidence{{Source: "node-health", Metric: "underutilizedNodes", Value: fmt.Sprintf("%d", frag.UnderutilizedNodes), Detail: "usage reported by agents"}},
			Confidence:      0.7,
			Uncertainty:     "Low usage measured over the last heartbeat can be a quiet period. Reducing node count may reduce redundancy.",
			ExpectedOutcome: "Consolidating low-usage replicas frees whole nodes for larger workloads.",
		})
	}

	// --- Workload-level risk, degraded state and failure loops ---
	for _, w := range workloads {
		key := w.Metadata.Namespace + "/" + w.Metadata.Name
		// Failure loop: multiple recent failed/lost allocations or high restarts.
		recentFailures := 0
		var failingAllocs []*v1.Allocation
		for _, a := range allocs {
			if a.Spec.Workload != w.Metadata.Name || a.Metadata.Namespace != w.Metadata.Namespace {
				continue
			}
			if a.Status.LastFailure != nil && now.Sub(a.Status.LastFailure.OccurredAt) <= 15*time.Minute {
				recentFailures++
				failingAllocs = append(failingAllocs, a)
			}
		}
		if recentFailures >= 3 || (w.Status.RestartsTotal >= 3 && (w.Status.Phase == v1.WorkloadDegraded || w.Status.Phase == v1.WorkloadFailed)) {
			sum := intelligence.SummarizeIncident(w, allocs, nodes, events, now)
			var ev []v1.Evidence
			for _, h := range sum.Hypotheses {
				if len(ev) >= 5 {
					break
				}
				ev = append(ev, v1.Evidence{Source: "diagnosis", Metric: h.Cause, Value: fmt.Sprintf("confidence %.0f%%", h.Confidence*100), Detail: h.Detail})
			}
			ev = append(ev, v1.Evidence{Source: "workload", Metric: "restartsTotal", Value: fmt.Sprintf("%d", w.Status.RestartsTotal)})
			add("incident:workload:"+key, w.Metadata.Namespace, v1.RecommendationSpec{
				Kind: v1.RecIncident, Severity: v1.SeverityCritical,
				Title:        fmt.Sprintf("Workload %s is failing repeatedly", w.Metadata.Name),
				Summary:      fmt.Sprintf("%d recent allocation failures and %d total restarts; workload phase is %s.", recentFailures, w.Status.RestartsTotal, w.Status.Phase),
				ResourceKind: v1.KindWorkload, ResourceNamespace: w.Metadata.Namespace, ResourceName: w.Metadata.Name,
				Observed:        fmt.Sprintf("workload phase %s (%s); %d failures in the last 15 minutes; %d total restarts", w.Status.Phase, w.Status.Message, recentFailures, w.Status.RestartsTotal),
				Decision:        "Inspect the workload logs and the ranked hypotheses; restart policies are still applied by the allocation controller.",
				Rationale:       "Repeated failures in a short window point to a persistent cause such as a bad command, missing file, resource limit or dependency outage.",
				Evidence:        ev,
				Confidence:      0.8,
				Uncertainty:     sum.Uncertainty,
				ExpectedOutcome: "Fixing the most likely cause should stop the restart loop; automatic restarts alone are unlikely to solve it.",
			})
		} else if w.Status.Phase == v1.WorkloadDegraded || w.Status.Phase == v1.WorkloadFailed {
			sum := intelligence.SummarizeIncident(w, allocs, nodes, events, now)
			sev := v1.SeverityWarning
			if w.Status.Phase == v1.WorkloadFailed {
				sev = v1.SeverityCritical
			}
			var ev []v1.Evidence
			for _, h := range sum.Hypotheses {
				if len(ev) >= 4 {
					break
				}
				ev = append(ev, v1.Evidence{Source: "diagnosis", Metric: h.Cause, Value: fmt.Sprintf("confidence %.0f%%", h.Confidence*100), Detail: h.Detail})
			}
			add("health:workload:"+key, w.Metadata.Namespace, v1.RecommendationSpec{
				Kind: v1.RecHealth, Severity: sev,
				Title:        fmt.Sprintf("Workload %s is %s", w.Metadata.Name, strings.ToLower(w.Status.Phase)),
				Summary:      w.Status.Message,
				ResourceKind: v1.KindWorkload, ResourceNamespace: w.Metadata.Namespace, ResourceName: w.Metadata.Name,
				Observed:        fmt.Sprintf("phase %s: %d of %d replicas running, %d pending, %d failed, %d restarts", w.Status.Phase, w.Status.RunningReplicas, w.Spec.Replicas, w.Status.PendingReplicas, w.Status.FailedReplicas, w.Status.RestartsTotal),
				Decision:        "Review the hypotheses and recent events; the workload is not at its desired availability.",
				Rationale:       "The workload controller reports fewer ready replicas than requested.",
				Evidence:        ev,
				Confidence:      0.85,
				Uncertainty:     sum.Uncertainty,
				ExpectedOutcome: "Resolving the listed causes restores the desired replica count.",
			})
		}

		// Risk.
		_ = key
		risk := intelligence.AssessRisk(w, allocs, nodes, now, false)
		if (risk.Level == "high" || risk.Level == "critical") && w.Spec.Replicas > 0 {
			add("risk:workload:"+w.Metadata.Namespace+"/"+w.Metadata.Name, w.Metadata.Namespace, v1.RecommendationSpec{
				Kind: v1.RecRisk, Severity: map[bool]string{true: v1.SeverityCritical, false: v1.SeverityWarning}[risk.Level == "critical"],
				Title:        fmt.Sprintf("Deployment risk for %s is %s (%.0f/100)", w.Metadata.Name, risk.Level, risk.Score),
				Summary:      risk.Rationale,
				ResourceKind: v1.KindWorkload, ResourceNamespace: w.Metadata.Namespace, ResourceName: w.Metadata.Name,
				Observed: risk.Observed, Decision: risk.Decision, Rationale: risk.Rationale,
				Evidence: risk.Evidence, Confidence: risk.Confidence, Uncertainty: risk.Uncertainty, ExpectedOutcome: risk.ExpectedOutcome,
			})
		}

		// Unschedulable replicas.
		pendingOld := 0
		var pendingName string
		for _, a := range allocs {
			if a.Spec.Workload == w.Metadata.Name && a.Metadata.Namespace == w.Metadata.Namespace && a.Status.Phase == v1.AllocPending && now.Sub(a.Metadata.CreatedAt) > 15*time.Second {
				pendingOld++
				pendingName = a.Metadata.Name
			}
		}
		if pendingOld > 0 {
			reason := "waiting for placement"
			if dec, err := storage.SchedulerDecisions.Get(ctx, e.store, w.Metadata.Namespace, "alloc-"+pendingName); err == nil && dec.Spec.Reason != "" {
				reason = dec.Spec.Reason
			}
			add("scheduling:workload:"+key, w.Metadata.Namespace, v1.RecommendationSpec{
				Kind: v1.RecScheduling, Severity: v1.SeverityWarning,
				Title:        fmt.Sprintf("%d replica(s) of %s cannot be scheduled", pendingOld, w.Metadata.Name),
				Summary:      reason,
				ResourceKind: v1.KindWorkload, ResourceNamespace: w.Metadata.Namespace, ResourceName: w.Metadata.Name,
				Observed:  fmt.Sprintf("%d pending allocations older than 15s; latest scheduler reason: %s", pendingOld, reason),
				Decision:  "Add capacity, relax placement constraints (nodeSelector, required affinity) or reduce requests.",
				Rationale: "Pending allocations that stay unscheduled mean no node passes the hard filters.",
				Evidence: []v1.Evidence{
					{Source: "scheduler", Metric: "pendingAllocations", Value: fmt.Sprintf("%d", pendingOld)},
					{Source: "scheduler", Metric: "reason", Value: reason},
				},
				Confidence:      0.9,
				Uncertainty:     "Capacity freed by other workloads may allow placement later. Maintenance windows on schedulable nodes also block placement.",
				ExpectedOutcome: "Relaxing constraints or adding a node lets the scheduler place the replicas.",
			})
		}
	}

	// --- Cluster capacity forecast from node samples in 30s buckets ---
	type bucket struct {
		cpuSum, memSum float64
		n              int
	}
	buckets := map[int64]*bucket{}
	for _, n := range nodes {
		if n.Status.Phase != v1.NodeReady {
			continue
		}
		samples, err := e.store.ListSamples(ctx, storage.SampleFilter{Kind: "node", Name: n.Metadata.Name, Since: now.Add(-30 * time.Minute), Limit: 60})
		if err != nil {
			return err
		}
		for _, s := range samples {
			b := s.Timestamp.Unix() / 30
			bk := buckets[b]
			if bk == nil {
				bk = &bucket{}
				buckets[b] = bk
			}
			bk.cpuSum += s.CPUPercent
			bk.memSum += s.MemoryPercent
			bk.n++
		}
	}
	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if len(keys) >= 5 {
		cpuSeries := make([]float64, 0, len(keys))
		memSeries := make([]float64, 0, len(keys))
		for _, k := range keys {
			bk := buckets[k]
			cpuSeries = append(cpuSeries, bk.cpuSum/float64(bk.n))
			memSeries = append(memSeries, bk.memSum/float64(bk.n))
		}
		cf := ClusterForecast{Samples: len(keys), CPUPercentNow: round1(cpuSeries[len(cpuSeries)-1]), MemoryPercentNow: round1(memSeries[len(memSeries)-1])}
		cpuTrend := intelligence.LinearTrend(cpuSeries)
		memTrend := intelligence.LinearTrend(memSeries)
		cf.Confidence = intelligence.ConfidenceFromTrend(cpuTrend)
		if eta, ok := intelligence.SecondsToThreshold(cpuSeries, 30*time.Second, 90); ok {
			secs := int64(eta.Seconds())
			cf.CPUExhaustionETA = &secs
			if eta <= 2*time.Hour {
				add("forecast:cluster:cpu", v1.DefaultNamespace, v1.RecommendationSpec{
					Kind: v1.RecForecast, Severity: v1.SeverityWarning,
					Title:        fmt.Sprintf("Cluster CPU may reach 90%% in about %s", humanDuration(eta)),
					Summary:      fmt.Sprintf("Average CPU usage across ready nodes is %.1f%% and rising %.2f%% per minute.", cf.CPUPercentNow, toTrendSummary(cpuTrend, 30).PerMinute),
					ResourceKind: v1.KindCluster, ResourceName: v1.DefaultCluster,
					Observed:  fmt.Sprintf("cluster average CPU %.1f%%, %.2f%% per minute over %d buckets (R²=%.2f)", cf.CPUPercentNow, toTrendSummary(cpuTrend, 30).PerMinute, len(keys), cpuTrend.R2),
					Decision:  "Plan additional CPU capacity or reduce CPU requests before the projected time.",
					Rationale: "The aggregate usage trend projects the 90% level within two hours.",
					Evidence: []v1.Evidence{
						{Source: "cluster-forecast", Metric: "cpuPercent", Value: fmt.Sprintf("%.1f%%", cf.CPUPercentNow)},
						{Source: "cluster-forecast", Metric: "slopePerMinute", Value: fmt.Sprintf("%.2f%%/min", toTrendSummary(cpuTrend, 30).PerMinute)},
						{Source: "cluster-forecast", Metric: "eta", Value: humanDuration(eta)},
					},
					Confidence:      cf.Confidence,
					Uncertainty:     "The projection is a linear fit of aggregated agent samples. New workloads or completed ones change the trend.",
					ExpectedOutcome: fmt.Sprintf("Without changes, cluster CPU usage is expected to approach 90%% in about %s.", humanDuration(eta)),
				})
			}
		}
		if eta, ok := intelligence.SecondsToThreshold(memSeries, 30*time.Second, 90); ok {
			secs := int64(eta.Seconds())
			cf.MemoryExhaustionETA = &secs
			if eta <= 2*time.Hour {
				add("forecast:cluster:memory", v1.DefaultNamespace, v1.RecommendationSpec{
					Kind: v1.RecForecast, Severity: v1.SeverityWarning,
					Title:        fmt.Sprintf("Cluster memory may reach 90%% in about %s", humanDuration(eta)),
					Summary:      fmt.Sprintf("Average memory usage across ready nodes is %.1f%% and rising %.2f%% per minute.", cf.MemoryPercentNow, toTrendSummary(memTrend, 30).PerMinute),
					ResourceKind: v1.KindCluster, ResourceName: v1.DefaultCluster,
					Observed:  fmt.Sprintf("cluster average memory %.1f%%, %.2f%% per minute over %d buckets (R²=%.2f)", cf.MemoryPercentNow, toTrendSummary(memTrend, 30).PerMinute, len(keys), memTrend.R2),
					Decision:  "Plan additional memory capacity or reduce memory usage before the projected time.",
					Rationale: "The aggregate usage trend projects the 90% level within two hours.",
					Evidence: []v1.Evidence{
						{Source: "cluster-forecast", Metric: "memoryPercent", Value: fmt.Sprintf("%.1f%%", cf.MemoryPercentNow)},
						{Source: "cluster-forecast", Metric: "slopePerMinute", Value: fmt.Sprintf("%.2f%%/min", toTrendSummary(memTrend, 30).PerMinute)},
						{Source: "cluster-forecast", Metric: "eta", Value: humanDuration(eta)},
					},
					Confidence:      intelligence.ConfidenceFromTrend(memTrend),
					Uncertainty:     "The projection is a linear fit of aggregated agent samples.",
					ExpectedOutcome: fmt.Sprintf("Without changes, cluster memory usage is expected to approach 90%% in about %s.", humanDuration(eta)),
				})
			}
		}
		assessment.ClusterForecast = cf
	} else {
		assessment.ClusterForecast = ClusterForecast{Note: "not enough samples yet for a cluster forecast"}
	}

	// --- Persist recommendations ---
	seen := map[string]bool{}
	created := 0
	for _, c := range candidates {
		name := recName(c.key)
		ns := c.ns
		if ns == "" {
			ns = v1.DefaultNamespace
		}
		seen[ns+"/"+name] = true
		if c.spec.ResourceNamespace == "" {
			c.spec.ResourceNamespace = ns
		}
		existing, err := storage.Recommendations.Get(ctx, e.store, ns, name)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return err
		}
		if err == nil {
			if existing.Status.State == "dismissed" && existing.Spec.EvidenceSignature == c.spec.EvidenceSignature {
				continue
			}
			existing.Spec = c.spec
			existing.Status.LastRefreshed = now
			if existing.Status.State == "dismissed" {
				existing.Status.State = "open"
				existing.Status.DismissedBy = ""
				existing.Status.DismissedAt = nil
				existing.Status.DismissReason = ""
			}
			if uerr := storage.Recommendations.Update(ctx, e.store, existing); uerr != nil && !errors.Is(uerr, storage.ErrConflict) {
				return uerr
			}
			continue
		}
		rec := &v1.Recommendation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRecommendation},
			Metadata: v1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{"bowline.io/managed-by": "intelligence", "bowline.io/kind": c.spec.Kind, "bowline.io/severity": c.spec.Severity}},
			Spec:     c.spec,
			Status:   v1.RecommendationStatus{State: "open", FirstSeenAt: now, LastRefreshed: now},
		}
		if err := storage.Recommendations.Create(ctx, e.store, rec); err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				continue
			}
			return err
		}
		created++
		if e.bus != nil {
			evType := v1.EventNormal
			sev := v1.SeverityInfo
			if c.spec.Severity == v1.SeverityWarning {
				evType = v1.EventNormal
				sev = v1.SeverityInfo
			}
			if c.spec.Severity == v1.SeverityCritical {
				evType = v1.EventWarning
				sev = v1.SeverityWarning
			}
			e.bus.Emit(ctx, &v1.Event{
				Type: evType, Reason: "RecommendationCreated", Severity: sev, Source: "intelligence", Actor: "intelligence",
				Message: fmt.Sprintf("[%s] %s: %s", c.spec.Severity, c.spec.Title, c.spec.Decision),
				Kind:    v1.KindRecommendation, Namespace: ns, Name: name,
				Labels: map[string]string{"recKind": c.spec.Kind, "severity": c.spec.Severity, "resourceKind": c.spec.ResourceKind, "resourceName": c.spec.ResourceName},
			})
		}
	}
	// Remove open recommendations that no longer apply (resolved conditions).
	all, err := storage.Recommendations.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	for _, r := range all {
		if r.Metadata.Labels["bowline.io/managed-by"] != "intelligence" {
			continue
		}
		if seen[r.Metadata.Namespace+"/"+r.Metadata.Name] {
			continue
		}
		// Remove recommendations that were not produced in this cycle.
		if _, derr := storage.Recommendations.Delete(ctx, e.store, r.Metadata.Namespace, r.Metadata.Name); derr != nil && !errors.Is(derr, storage.ErrNotFound) {
			return derr
		}
	}
	assessment.Recommendations = len(candidates)
	_ = created

	e.mu.Lock()
	e.assessment = assessment
	e.lastDemand = demand
	e.lastRefresh = now
	e.mu.Unlock()
	return nil
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Risk computes a live deployment risk report for a deployed workload.
func (e *Engine) Risk(ctx context.Context, ns, name string) (*intelligence.RiskReport, error) {
	w, err := storage.Workloads.Get(ctx, e.store, ns, name)
	if err != nil {
		return nil, err
	}
	nodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	allocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	report := intelligence.AssessRisk(w, allocs, nodes, e.now(), false)
	return &report, nil
}

// ProposedRisk computes risk for a manifest that has not been deployed.
func (e *Engine) ProposedRisk(ctx context.Context, w *v1.Workload) (*intelligence.RiskReport, error) {
	nodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	allocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	report := intelligence.AssessRisk(w, allocs, nodes, e.now(), true)
	return &report, nil
}

// Incident builds a correlated incident summary for a workload.
func (e *Engine) Incident(ctx context.Context, ns, name string) (*intelligence.IncidentSummary, error) {
	w, err := storage.Workloads.Get(ctx, e.store, ns, name)
	if err != nil {
		return nil, err
	}
	nodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	allocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	events, err := e.store.ListEvents(ctx, storage.EventFilter{Namespace: ns, Limit: 400})
	if err != nil {
		return nil, err
	}
	sum := intelligence.SummarizeIncident(w, allocs, nodes, events, e.now())
	return &sum, nil
}

// Fragmentation computes a live fragmentation report.
func (e *Engine) Fragmentation(ctx context.Context) (*intelligence.FragmentationReport, error) {
	nodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	allocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return nil, err
	}
	rep := intelligence.AnalyzeFragmentation(nodes, allocs, intelligence.DefaultUnit)
	return &rep, nil
}
