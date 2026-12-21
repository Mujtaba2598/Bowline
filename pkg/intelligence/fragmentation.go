package intelligence

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// DefaultUnit is the reference workload unit used to measure fragmentation:
// 250m CPU and 128 MiB memory.
var DefaultUnit = v1.ResourceList{CPU: 250, Memory: 128 << 20}

// NodeFragmentation describes the free capacity of one node relative to a
// reference unit.
type NodeFragmentation struct {
	Node                string          `json:"node"`
	Ready               bool            `json:"ready"`
	Allocatable         v1.ResourceList `json:"allocatable"`
	Allocated           v1.ResourceList `json:"allocated"`
	Free                v1.ResourceList `json:"free"`
	CPUStrandedMilli    int64           `json:"cpuStrandedMilli"`
	MemoryStrandedBytes int64           `json:"memoryStrandedBytes"`
	Fragmented          bool            `json:"fragmented"`
	CPUUsagePercent     float64         `json:"cpuUsagePercent,omitempty"`
	MemoryUsagePercent  float64         `json:"memoryUsagePercent,omitempty"`
}

// FragmentationReport summarizes how much free capacity cannot be used by a
// reference workload unit.
type FragmentationReport struct {
	Unit                  v1.ResourceList     `json:"unit"`
	Nodes                 []NodeFragmentation `json:"nodes"`
	TotalFreeCPU          int64               `json:"totalFreeCpuMilli"`
	TotalFreeMemory       int64               `json:"totalFreeMemoryBytes"`
	StrandedCPU           int64               `json:"strandedCpuMilli"`
	StrandedMemory        int64               `json:"strandedMemoryBytes"`
	StrandedCPUPercent    float64             `json:"strandedCpuPercent"`
	StrandedMemoryPercent float64             `json:"strandedMemoryPercent"`
	FragmentedNodes       int                 `json:"fragmentedNodes"`
	ReadyNodes            int                 `json:"readyNodes"`
	UnderutilizedNodes    int                 `json:"underutilizedNodes"`
	IdleNodesWithCapacity int                 `json:"idleNodesWithCapacity"`
}

// AnalyzeFragmentation computes per-node free capacity and stranded resources
// from actual node capacities and active allocation requests.
func AnalyzeFragmentation(nodes []*v1.Node, allocs []*v1.Allocation, unit v1.ResourceList) FragmentationReport {
	if unit.IsZero() {
		unit = DefaultUnit
	}
	report := FragmentationReport{Unit: unit}
	used := scheduler.UsedResources(allocs)
	for _, n := range nodes {
		if n.Status.Phase != v1.NodeReady || n.Spec.Unschedulable {
			continue
		}
		report.ReadyNodes++
		allocatable := n.Status.Allocatable
		if allocatable.IsZero() {
			allocatable = n.Status.Capacity
		}
		u := used[n.Metadata.Name]
		free := allocatable.Sub(u)
		if free.CPU < 0 {
			free.CPU = 0
		}
		if free.Memory < 0 {
			free.Memory = 0
		}
		nf := NodeFragmentation{
			Node:               n.Metadata.Name,
			Ready:              true,
			Allocatable:        allocatable,
			Allocated:          u,
			Free:               free,
			CPUUsagePercent:    n.Status.Usage.CPUPercent,
			MemoryUsagePercent: n.Status.Usage.MemoryPercent,
		}
		if free.CPU >= unit.CPU && free.Memory < unit.Memory {
			nf.CPUStrandedMilli = free.CPU
		}
		if free.Memory >= unit.Memory && free.CPU < unit.CPU {
			nf.MemoryStrandedBytes = free.Memory
		}
		if nf.CPUStrandedMilli > 0 || nf.MemoryStrandedBytes > 0 {
			nf.Fragmented = true
			report.FragmentedNodes++
		}
		report.TotalFreeCPU += free.CPU
		report.TotalFreeMemory += free.Memory
		report.StrandedCPU += nf.CPUStrandedMilli
		report.StrandedMemory += nf.MemoryStrandedBytes
		if u.IsZero() && !free.IsZero() {
			report.IdleNodesWithCapacity++
		}
		// A node is underutilized when the agent reports low usage while it
		// already runs at least one allocation.
		if !u.IsZero() && n.Status.Usage.CPUPercent > 0 && n.Status.Usage.CPUPercent < 20 && n.Status.Usage.MemoryPercent < 30 {
			report.UnderutilizedNodes++
		}
		report.Nodes = append(report.Nodes, nf)
	}
	sort.Slice(report.Nodes, func(i, j int) bool { return report.Nodes[i].Node < report.Nodes[j].Node })
	if report.TotalFreeCPU > 0 {
		report.StrandedCPUPercent = Round1(100 * float64(report.StrandedCPU) / float64(report.TotalFreeCPU))
	}
	if report.TotalFreeMemory > 0 {
		report.StrandedMemoryPercent = Round1(100 * float64(report.StrandedMemory) / float64(report.TotalFreeMemory))
	}
	return report
}

// RiskFactor is one scored contributor to a deployment risk score.
type RiskFactor struct {
	Name         string  `json:"name"`
	Detail       string  `json:"detail"`
	Weight       float64 `json:"weight"`
	Score        float64 `json:"score"`
	Contribution float64 `json:"contribution"`
}

// RiskReport is an explainable deployment-risk assessment.
type RiskReport struct {
	Workload        string        `json:"workload"`
	Namespace       string        `json:"namespace"`
	Score           float64       `json:"score"`
	Level           string        `json:"level"`
	Factors         []RiskFactor  `json:"factors"`
	Observed        string        `json:"observed"`
	Decision        string        `json:"decision"`
	Rationale       string        `json:"rationale"`
	Evidence        []v1.Evidence `json:"evidence"`
	Confidence      float64       `json:"confidence"`
	Uncertainty     string        `json:"uncertainty"`
	ExpectedOutcome string        `json:"expectedOutcome"`
	Proposed        bool          `json:"proposed,omitempty"`
}

func addFactor(report *RiskReport, name, detail string, weight, score float64) {
	score = Clamp(score, 0, 100)
	contrib := weight * score / 100
	report.Factors = append(report.Factors, RiskFactor{Name: name, Detail: detail, Weight: weight, Score: Round1(score), Contribution: Round1(contrib)})
}

func nodeMatches(runtime string, w *v1.Workload, n *v1.Node) bool {
	if n.Status.Phase != v1.NodeReady || n.Spec.Unschedulable {
		return false
	}
	if !n.RuntimeAvailable(runtime) {
		return false
	}
	labels := scheduler.NodeLabels(n)
	for k, v := range w.Spec.NodeSelector {
		if labels[k] != v {
			return false
		}
	}
	if w.Spec.Affinity != nil && w.Spec.Affinity.NodeAffinity != nil {
		for k, v := range w.Spec.Affinity.NodeAffinity.Required {
			if labels[k] != v {
				return false
			}
		}
	}
	return true
}

// AssessRisk scores the deployment risk of a workload. For a deployed
// workload, pass its allocations. For a proposed manifest, pass nil
// allocations and set proposed=true.
func AssessRisk(w *v1.Workload, allocs []*v1.Allocation, nodes []*v1.Node, now time.Time, proposed bool) RiskReport {
	report := RiskReport{
		Workload:  w.Metadata.Name,
		Namespace: w.Metadata.Namespace,
		Proposed:  proposed,
	}
	replicas := w.Spec.Replicas
	runtimeName := w.Spec.Runtime
	if runtimeName == "" {
		runtimeName = v1.RuntimeProcess
	}

	// Gather allocations that belong to this workload.
	var mine []*v1.Allocation
	for _, a := range allocs {
		if a.Spec.Workload == w.Metadata.Name && a.Metadata.Namespace == w.Metadata.Namespace {
			mine = append(mine, a)
		}
	}
	runningByNode := map[string]int{}
	var running, pending, failed int
	restartsRecent := 0
	var restartDetails []string
	for _, a := range mine {
		switch a.Status.Phase {
		case v1.AllocRunning:
			running++
			runningByNode[a.Spec.Node]++
		case v1.AllocPending, v1.AllocScheduled, v1.AllocStarting:
			pending++
		case v1.AllocFailed, v1.AllocLost:
			failed++
		}
		if a.Status.LastFailure != nil && now.Sub(a.Status.LastFailure.OccurredAt) <= time.Hour {
			restartsRecent++
			restartDetails = append(restartDetails, fmt.Sprintf("%s: %s", a.Metadata.Name, a.Status.LastFailure.Reason))
		}
	}

	// Eligible nodes for this workload's hard constraints.
	var eligible []*v1.Node
	for _, n := range nodes {
		if nodeMatches(runtimeName, w, n) {
			eligible = append(eligible, n)
		}
	}

	// 1. Redundancy.
	if replicas == 1 {
		addFactor(&report, "single-replica", "replicas=1: one failure removes all capacity for this workload", 20, 100)
	} else if replicas == 0 {
		addFactor(&report, "scaled-to-zero", "replicas=0: the workload serves no traffic", 20, 0)
	}
	// 2. Co-location of replicas.
	if replicas > 1 {
		maxOnOne := 0
		maxNode := ""
		for node, c := range runningByNode {
			if c > maxOnOne {
				maxOnOne = c
				maxNode = node
			}
		}
		if maxOnOne > 1 {
			score := 60.0
			if maxOnOne == int(replicas) {
				score = 100
			}
			addFactor(&report, "replica-colocation", fmt.Sprintf("%d of %d running replicas are on node %s", maxOnOne, replicas, maxNode), 15, score)
		}
	}
	// 3. Eligible capacity.
	if int(replicas) > 0 {
		score := 0.0
		detail := fmt.Sprintf("%d eligible nodes for %d replicas", len(eligible), replicas)
		if len(eligible) == 0 {
			score = 100
		} else {
			// Check whether at least `replicas` distinct nodes could host one
			// replica each using requests.
			req := w.Spec.Resources.Requests
			used := scheduler.UsedResources(allocs)
			fit := 0
			for _, n := range eligible {
				allocatable := n.Status.Allocatable
				if allocatable.IsZero() {
					allocatable = n.Status.Capacity
				}
				if allocatable.Sub(used[n.Metadata.Name]).GTE(req) {
					fit++
				}
			}
			needed := int(replicas)
			if fit < needed {
				score = 100 * float64(needed-fit) / float64(needed)
				detail = fmt.Sprintf("only %d eligible nodes can currently fit one replica, %d replicas requested", fit, needed)
			}
		}
		if score > 0 {
			addFactor(&report, "eligible-capacity", detail, 15, score)
		}
	}
	// 4. Node pressure on hosting nodes (or eligible nodes for a proposed manifest).
	pressure := 0.0
	pressureNode := ""
	inspect := eligible
	if len(runningByNode) > 0 {
		inspect = nil
		for _, n := range nodes {
			if runningByNode[n.Metadata.Name] > 0 {
				inspect = append(inspect, n)
			}
		}
	}
	for _, n := range inspect {
		p := math.Max(n.Status.Usage.CPUPercent, n.Status.Usage.MemoryPercent)
		if p > pressure {
			pressure = p
			pressureNode = n.Metadata.Name
		}
	}
	if pressure > 60 {
		score := 100 * (pressure - 60) / 40
		addFactor(&report, "node-pressure", fmt.Sprintf("node %s reports %.0f%% peak CPU/memory usage", pressureNode, pressure), 15, score)
	}
	// 5. Recent restarts.
	if restartsRecent > 0 {
		score := 60.0
		if restartsRecent >= 3 {
			score = 100
		}
		addFactor(&report, "recent-failures", fmt.Sprintf("%d allocation failures in the last hour (%s)", restartsRecent, strings.Join(restartDetails, ", ")), 15, score)
	}
	// 6. Operational safeguards.
	safeguardScore := 0.0
	var safeguardNotes []string
	if w.Spec.Resources.Limits.CPU == 0 && w.Spec.Resources.Limits.Memory == 0 {
		safeguardScore += 50
		safeguardNotes = append(safeguardNotes, "no CPU or memory limits are set")
	}
	if w.Spec.HealthCheck == nil {
		safeguardScore += 30
		safeguardNotes = append(safeguardNotes, "no health check is configured")
	}
	if safeguardScore > 0 {
		addFactor(&report, "safeguards", strings.Join(safeguardNotes, "; "), 10, safeguardScore)
	}
	// 7. Cluster capacity headroom for this workload's requests.
	if len(eligible) > 0 && replicas > 0 {
		used := scheduler.UsedResources(allocs)
		req := w.Spec.Resources.Requests
		var totalCap, totalFree v1.ResourceList
		for _, n := range eligible {
			cap := n.Status.Allocatable
			if cap.IsZero() {
				cap = n.Status.Capacity
			}
			totalCap = totalCap.Add(cap)
			free := cap.Sub(used[n.Metadata.Name])
			totalFree = totalFree.Add(free)
		}
		need := v1.ResourceList{CPU: req.CPU * int64(replicas), Memory: req.Memory * int64(replicas)}
		var cpuHeadroom, memHeadroom float64 = 1, 1
		if totalCap.CPU > 0 {
			cpuHeadroom = float64(totalFree.CPU-need.CPU) / float64(totalCap.CPU)
		}
		if totalCap.Memory > 0 {
			memHeadroom = float64(totalFree.Memory-need.Memory) / float64(totalCap.Memory)
		}
		worst := math.Min(cpuHeadroom, memHeadroom)
		if worst < 0.15 {
			score := 100 * (0.15 - worst) / 0.15
			if worst < 0 {
				score = 100
			}
			addFactor(&report, "capacity-headroom", fmt.Sprintf("remaining free capacity on eligible nodes after placement would be %.0f%% of total", math.Max(0, worst)*100), 10, score)
		}
	}

	// Weighted risk score. Factor weights add up to 100 when all apply.
	var total float64
	for _, f := range report.Factors {
		total += f.Contribution
	}
	report.Score = Round1(Clamp(total, 0, 100))
	switch {
	case report.Score < 25:
		report.Level = "low"
	case report.Score < 50:
		report.Level = "medium"
	case report.Score < 75:
		report.Level = "high"
	default:
		report.Level = "critical"
	}

	// Decision record.
	report.Observed = fmt.Sprintf("workload %s/%s requests %d replicas on runtime %s; %d running, %d pending, %d failed allocations; %d eligible nodes; %d recent failures",
		w.Metadata.Namespace, w.Metadata.Name, replicas, runtimeName, running, pending, failed, len(eligible), restartsRecent)
	report.Decision = fmt.Sprintf("deployment risk is %s (score %.1f/100)", report.Level, report.Score)
	var top []string
	for _, f := range report.Factors {
		if f.Contribution > 0 {
			top = append(top, f.Name)
		}
	}
	if len(top) == 0 {
		report.Rationale = "no risk factor scored above zero: replication, capacity, node pressure and safeguards all look adequate"
		report.ExpectedOutcome = "deployment is expected to run within current capacity"
	} else {
		report.Rationale = "risk is driven by: " + strings.Join(top, ", ")
		report.ExpectedOutcome = "if deployed as requested, expect " + top[0] + " to be the main source of instability"
		if report.Level == "low" || report.Level == "medium" {
			report.ExpectedOutcome = "deployment is expected to run; review the listed factors to reduce residual risk"
		}
	}
	for _, f := range report.Factors {
		report.Evidence = append(report.Evidence, v1.Evidence{Source: "risk-analysis", Metric: f.Name, Value: fmt.Sprintf("%.0f/100", f.Score), Detail: f.Detail})
	}
	// Confidence depends on how much live data backs the score.
	conf := 0.85
	if proposed || len(mine) == 0 {
		conf = 0.7
	}
	haveUsage := false
	for _, n := range nodes {
		if !n.Status.HeartbeatAt.IsZero() && n.Status.Usage.CPUPercent > 0 {
			haveUsage = true
			break
		}
	}
	if !haveUsage {
		conf -= 0.1
	}
	if len(nodes) == 0 {
		conf = 0.3
	}
	report.Confidence = Round1(Clamp(conf, 0, 0.95))
	report.Uncertainty = "This score is a heuristic over current cluster state, not a prediction of failure. Node pressure uses the last reported agent usage. External causes (network, upstream services, bad releases) are not observed."
	if proposed {
		report.Uncertainty += " The manifest has not been deployed, so placement is estimated from eligible nodes."
	}
	return report
}
