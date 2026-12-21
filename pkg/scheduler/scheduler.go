// Package scheduler implements Bowline's placement engine.
//
// The engine is pure: it takes a snapshot of nodes, allocations, the workload
// and the pending allocation, and returns a placement decision together with a
// per-node explanation. It never mutates its inputs. The same code powers real
// scheduling, the scheduling explanation API, placement simulation and the
// digital twin.
package scheduler

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// Scoring weights. They are fixed so that scheduling is deterministic and
// explanations are reproducible across versions.
const (
	weightHeadroom   = 0.45
	weightPack       = 0.55
	weightFrag       = 0.25
	weightSpread     = 0.20
	weightAffinity   = 0.10
	weightSpreadPack = 0.10
)

// Input is the state snapshot for one scheduling decision.
type Input struct {
	Now         time.Time
	Nodes       []*v1.Node
	Allocations []*v1.Allocation
	Workload    *v1.Workload
	Allocation  *v1.Allocation
	// PredictedDemand, when present, holds a forecast of per-replica resource
	// demand keyed by "namespace/workload". The scheduler never places a
	// replica below its declared requests; a forecast above the request raises
	// the effective request so that predicted load is reserved in advance.
	PredictedDemand map[string]v1.ResourceList
}

// Result is the outcome of a scheduling decision.
type Result struct {
	Node       string
	Scheduled  bool
	Reason     string
	Strategy   string
	Candidates []v1.ScoreBreakdown
	Duration   time.Duration
}

// UsedResources returns the requests allocated on each node by active
// allocations.
func UsedResources(allocs []*v1.Allocation) map[string]v1.ResourceList {
	used := map[string]v1.ResourceList{}
	for _, a := range allocs {
		if a == nil || !a.Active() || a.Spec.Node == "" {
			continue
		}
		used[a.Spec.Node] = used[a.Spec.Node].Add(a.Spec.Resources.Requests)
	}
	return used
}

// EffectiveRequest returns the resource request used for placement. When a
// demand forecast exists and is larger than the declared request, the
// forecast is used (predictive reservation).
func EffectiveRequest(in Input) (v1.ResourceList, bool) {
	req := in.Allocation.Spec.Resources.Requests
	if req.CPU == 0 && req.Memory == 0 && req.GPU == 0 {
		req = in.Workload.Spec.Resources.Requests
	}
	key := in.Workload.Metadata.Namespace + "/" + in.Workload.Metadata.Name
	pred, ok := in.PredictedDemand[key]
	if !ok {
		return req, false
	}
	eff := req
	used := false
	if pred.CPU > eff.CPU {
		eff.CPU = pred.CPU
		used = true
	}
	if pred.Memory > eff.Memory {
		eff.Memory = pred.Memory
		used = true
	}
	if pred.GPU > eff.GPU {
		eff.GPU = pred.GPU
		used = true
	}
	return eff, used
}

// domainOf returns the anti-affinity domain of a node for a topology key.
func domainOf(n *v1.Node, topologyKey string) string {
	if topologyKey == "" || topologyKey == v1.TopologyHostname {
		return n.Metadata.Name
	}
	if v, ok := n.Metadata.Labels[topologyKey]; ok && v != "" {
		return v
	}
	if v, ok := n.Spec.Labels[topologyKey]; ok && v != "" {
		return v
	}
	return n.Metadata.Name
}

// NodeLabels returns the merged labels of a node (metadata labels win).
func NodeLabels(n *v1.Node) map[string]string {
	out := make(map[string]string, len(n.Spec.Labels)+len(n.Metadata.Labels))
	for k, v := range n.Spec.Labels {
		out[k] = v
	}
	for k, v := range n.Metadata.Labels {
		out[k] = v
	}
	if _, ok := out[v1.TopologyHostname]; !ok {
		out[v1.TopologyHostname] = n.Metadata.Name
	}
	return out
}

func matchAll(labels, selector map[string]string) bool {
	for k, v := range selector {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// Schedule computes the placement decision for in.Allocation.
func Schedule(in Input) Result {
	start := time.Now()
	res := Result{Strategy: strategyOf(in.Workload)}
	allocs := make([]*v1.Allocation, 0, len(in.Allocations))
	for _, a := range in.Allocations {
		if a != nil && a.Metadata.Name != in.Allocation.Metadata.Name {
			allocs = append(allocs, a)
		}
	}
	used := UsedResources(allocs)
	effReq, predictive := EffectiveRequest(in)

	// Count existing replicas of this workload per node and per topology domain
	// so that replicas spread across nodes and domains.
	replicasOnNode := map[string]int{}
	domainsUsed := map[string]map[string]bool{}
	aa := antiAffinityOf(in.Workload)
	topo := ""
	if aa != nil {
		topo = aa.TopologyKey
	}
	for _, a := range allocs {
		if !a.Active() || a.Spec.Node == "" || a.Spec.Workload != in.Workload.Metadata.Name {
			continue
		}
		if a.Metadata.Namespace != in.Workload.Metadata.Namespace {
			continue
		}
		replicasOnNode[a.Spec.Node]++
		if aa != nil {
			d := domainOfName(a.Spec.Node, topo, in.Nodes)
			if domainsUsed[d] == nil {
				domainsUsed[d] = map[string]bool{}
			}
			domainsUsed[d][a.Spec.Workload] = true
		}
	}

	candidates := make([]v1.ScoreBreakdown, 0, len(in.Nodes))
	var feasible []v1.ScoreBreakdown
	for _, n := range in.Nodes {
		c := v1.ScoreBreakdown{Node: n.Metadata.Name, Breakdown: map[string]float64{}}
		reason := filterNode(n, in, effReq, used, replicasOnNode, domainsUsed, topo)
		if reason != "" {
			c.Filtered = true
			c.FilterReason = reason
			candidates = append(candidates, c)
			continue
		}
		score := scoreNode(n, in, effReq, used, replicasOnNode)
		c.Score = score.total
		c.Breakdown = score.breakdown
		if predictive {
			c.Breakdown["predictiveReservation"] = 1
		}
		candidates = append(candidates, c)
		feasible = append(feasible, c)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Filtered != candidates[j].Filtered {
			return !candidates[i].Filtered
		}
		if candidates[i].Filtered {
			return candidates[i].Node < candidates[j].Node
		}
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].Node < candidates[j].Node
	})
	sort.SliceStable(feasible, func(i, j int) bool {
		if feasible[i].Score != feasible[j].Score {
			return feasible[i].Score > feasible[j].Score
		}
		return feasible[i].Node < feasible[j].Node
	})

	res.Candidates = candidates
	res.Duration = time.Since(start)

	if len(feasible) == 0 {
		res.Scheduled = false
		var parts []string
		for _, c := range candidates {
			parts = append(parts, c.Node+": "+c.FilterReason)
		}
		if len(parts) == 0 {
			res.Reason = "no nodes are registered in the cluster"
		} else {
			res.Reason = fmt.Sprintf("0/%d nodes are feasible (%s)", len(in.Nodes), strings.Join(parts, "; "))
		}
		return res
	}

	best := feasible[0]
	res.Scheduled = true
	res.Node = best.Node
	reqText := fmt.Sprintf("cpu=%dm memory=%s", effReq.CPU, humanBytes(effReq.Memory))
	if predictive {
		reqText += " (predictive reservation)"
	}
	res.Reason = fmt.Sprintf("selected node %s: score %.2f out of %d feasible nodes with %s and strategy %s",
		best.Node, best.Score, len(feasible), reqText, res.Strategy)
	return res
}

func domainOfName(node, topo string, nodes []*v1.Node) string {
	for _, n := range nodes {
		if n.Metadata.Name == node {
			return domainOf(n, topo)
		}
	}
	return node
}

func strategyOf(w *v1.Workload) string {
	if w != nil && w.Spec.SchedulingStrategy != "" {
		return w.Spec.SchedulingStrategy
	}
	return v1.StrategyBalanced
}

func antiAffinityOf(w *v1.Workload) *v1.AntiAffinity {
	if w != nil && w.Spec.Affinity != nil {
		return w.Spec.Affinity.AntiAffinity
	}
	return nil
}

// filterNode returns "" when the node passes every hard constraint, otherwise
// a human-readable reason.
func filterNode(n *v1.Node, in Input, req v1.ResourceList, used map[string]v1.ResourceList, replicasOnNode map[string]int, domainsUsed map[string]map[string]bool, topo string) string {
	if n.Status.Phase != v1.NodeReady {
		return fmt.Sprintf("node is not ready (phase %s)", n.Status.Phase)
	}
	if n.Spec.Unschedulable {
		if n.Spec.CordonReason != "" {
			return "node is cordoned: " + n.Spec.CordonReason
		}
		return "node is cordoned"
	}
	run := in.Allocation.Spec.Runtime
	if !n.RuntimeAvailable(run) {
		return fmt.Sprintf("runtime %q is not available on this node", run)
	}
	labels := NodeLabels(n)
	sel := in.Workload.Spec.NodeSelector
	if !matchAll(labels, sel) {
		return fmt.Sprintf("nodeSelector does not match (need %s, node labels %s)", formatSelector(sel), formatSelector(labels))
	}
	if in.Workload.Spec.Affinity != nil && in.Workload.Spec.Affinity.NodeAffinity != nil {
		required := in.Workload.Spec.Affinity.NodeAffinity.Required
		if !matchAll(labels, required) {
			return fmt.Sprintf("required node affinity does not match (need %s)", formatSelector(required))
		}
	}
	allocatable := n.Status.Allocatable
	if allocatable.IsZero() {
		allocatable = n.Status.Capacity
	}
	free := allocatable.Sub(used[n.Metadata.Name])
	if !free.GTE(req) {
		return fmt.Sprintf("insufficient resources: needs cpu=%dm memory=%s gpu=%d, free cpu=%dm memory=%s gpu=%d",
			req.CPU, humanBytes(req.Memory), req.GPU, free.CPU, humanBytes(free.Memory), free.GPU)
	}
	if aa := antiAffinityOf(in.Workload); aa != nil && aa.Required {
		dom := domainOf(n, topo)
		if topo == "" {
			dom = n.Metadata.Name
		}
		if domainsUsed[dom] != nil && domainsUsed[dom][in.Workload.Metadata.Name] {
			return fmt.Sprintf("required anti-affinity: topology domain %q already runs this workload", dom)
		}
	}
	return ""
}

type nodeScore struct {
	total     float64
	breakdown map[string]float64
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func scoreNode(n *v1.Node, in Input, req v1.ResourceList, used map[string]v1.ResourceList, replicasOnNode map[string]int) nodeScore {
	allocatable := n.Status.Allocatable
	if allocatable.IsZero() {
		allocatable = n.Status.Capacity
	}
	usedBefore := used[n.Metadata.Name]
	freeAfter := allocatable.Sub(usedBefore).Sub(req)

	cpuAfter := 0.0
	memAfter := 0.0
	if allocatable.CPU > 0 {
		cpuAfter = clamp01(1 - float64(freeAfter.CPU)/float64(allocatable.CPU))
	}
	if allocatable.Memory > 0 {
		memAfter = clamp01(1 - float64(freeAfter.Memory)/float64(allocatable.Memory))
	}
	avgAfter := (cpuAfter + memAfter) / 2
	worstAfter := math.Max(cpuAfter, memAfter)

	// Headroom: prefer the node with the most free capacity in its tightest
	// resource after placement.
	headroom := 100 * (1 - worstAfter)
	// Packing: prefer the node that becomes most utilized.
	pack := 100 * avgAfter
	// Fragmentation: prefer placements that leave balanced free capacity so
	// that one resource does not become stranded.
	frag := 100 * (1 - math.Abs(cpuAfter-memAfter))

	// Replica spread: strongly prefer nodes that do not yet run a replica of
	// this workload. This makes default placement spread replicas.
	spread := 100.0
	if replicasOnNode[n.Metadata.Name] > 0 {
		spread = 0
	}

	affinity := 0.0
	if w := in.Workload; w != nil && w.Spec.Affinity != nil && w.Spec.Affinity.NodeAffinity != nil {
		labels := NodeLabels(n)
		for _, term := range w.Spec.Affinity.NodeAffinity.Preferred {
			if term.Weight > 0 && matchAll(labels, term.MatchLabels) {
				affinity += float64(term.Weight)
			}
		}
		if affinity > 100 {
			affinity = 100
		}
	}

	var total float64
	switch strategyOf(in.Workload) {
	case v1.StrategyBinpack:
		total = weightPack*pack + weightFrag*frag + weightSpreadPack*spread + weightAffinity*affinity
	default:
		total = weightHeadroom*headroom + weightFrag*frag + weightSpread*spread + weightAffinity*affinity
	}
	return nodeScore{
		total: round2(total),
		breakdown: map[string]float64{
			"headroom":               round2(headroom),
			"packing":                round2(pack),
			"fragmentation":          round2(frag),
			"replicaSpread":          round2(spread),
			"preferredNodeAffinity":  round2(affinity),
			"cpuUtilizationAfter":    round2(cpuAfter * 100),
			"memoryUtilizationAfter": round2(memAfter * 100),
		},
	}
}

func formatSelector(sel map[string]string) string {
	if len(sel) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(sel))
	for k := range sel {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+sel[k])
	}
	return "{" + strings.Join(parts, ",") + "}"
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
