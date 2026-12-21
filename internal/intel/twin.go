package intel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// TwinChange is one hypothetical infrastructure change.
type TwinChange struct {
	// Op is one of: add-node, remove-node, drain-node, undrain-node,
	// scale-workload, add-workload.
	Op        string            `json:"op"`
	Node      string            `json:"node,omitempty"`
	Name      string            `json:"name,omitempty"`
	Namespace string            `json:"namespace,omitempty"`
	Capacity  *v1.ResourceList  `json:"capacity,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Runtimes  []string          `json:"runtimes,omitempty"`
	Replicas  *int32            `json:"replicas,omitempty"`
	Workload  *v1.Workload      `json:"workload,omitempty"`
	Deployed  *bool             `json:"deployed,omitempty"`
}

// TwinRequest is a digital twin simulation request.
type TwinRequest struct {
	Changes []TwinChange `json:"changes"`
}

// TwinCapacity is an aggregate capacity view.
type TwinCapacity struct {
	ReadyNodes             int     `json:"readyNodes"`
	CPUCapacityMilli       int64   `json:"cpuCapacityMilli"`
	CPUAllocatedMilli      int64   `json:"cpuAllocatedMilli"`
	CPUAllocatedPercent    float64 `json:"cpuAllocatedPercent"`
	MemoryCapacityBytes    int64   `json:"memoryCapacityBytes"`
	MemoryAllocatedBytes   int64   `json:"memoryAllocatedBytes"`
	MemoryAllocatedPercent float64 `json:"memoryAllocatedPercent"`
	ScheduledAllocations   int     `json:"scheduledAllocations"`
	UnplacedAllocations    int     `json:"unplacedAllocations"`
}

// TwinNodeProjection is the projected state of one node.
type TwinNodeProjection struct {
	Node                   string  `json:"node"`
	Simulated              bool    `json:"simulated"`
	Phase                  string  `json:"phase"`
	CPUCapacityMilli       int64   `json:"cpuCapacityMilli"`
	CPUAllocatedMilli      int64   `json:"cpuAllocatedMilli"`
	MemoryCapacityBytes    int64   `json:"memoryCapacityBytes"`
	MemoryAllocatedBytes   int64   `json:"memoryAllocatedBytes"`
	CPUAllocatedPercent    float64 `json:"cpuAllocatedPercent"`
	MemoryAllocatedPercent float64 `json:"memoryAllocatedPercent"`
	Allocations            int     `json:"allocations"`
	Change                 string  `json:"change,omitempty"`
}

// TwinPlacement is the simulated placement of one allocation.
type TwinPlacement struct {
	Allocation string `json:"allocation"`
	Workload   string `json:"workload"`
	Namespace  string `json:"namespace"`
	Node       string `json:"node,omitempty"`
	Scheduled  bool   `json:"scheduled"`
	Created    bool   `json:"created"`
	Reason     string `json:"reason"`
}

// TwinSummary holds simulation totals.
type TwinSummary struct {
	Placed             int      `json:"placed"`
	Unscheduled        int      `json:"unscheduled"`
	CreatedAllocations int      `json:"createdAllocations"`
	RemovedAllocations int      `json:"removedAllocations"`
	EvictedAllocations int      `json:"evictedAllocations"`
	Warnings           []string `json:"warnings,omitempty"`
}

// TwinResult is the complete digital twin simulation result.
type TwinResult struct {
	SimulatedAt time.Time            `json:"simulatedAt"`
	Applied     bool                 `json:"applied"` // always false: simulations never change the cluster
	Changes     []string             `json:"changes"`
	Placement   []TwinPlacement      `json:"placement"`
	Nodes       []TwinNodeProjection `json:"nodes"`
	Before      TwinCapacity         `json:"before"`
	After       TwinCapacity         `json:"after"`
	Summary     TwinSummary          `json:"summary"`
	Assumptions []string             `json:"assumptions"`
	Uncertainty string               `json:"uncertainty"`
}

func cloneJSON[T any](in T) (T, error) {
	var out T
	b, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(b, &out)
	return out, err
}

func twinAllocationName(workload string, slot int32) string {
	base := workload
	const maxBase = 48
	if len(base) > maxBase {
		base = strings.TrimRight(base[:maxBase], "-")
	}
	return fmt.Sprintf("%s-%d", base, slot)
}

func twinAllocationSpec(wl *v1.Workload, slot int32) v1.AllocationSpec {
	return v1.AllocationSpec{
		Workload: wl.Metadata.Name, Replica: slot, Runtime: wl.Spec.Runtime, Image: wl.Spec.Image,
		Command: append([]string(nil), wl.Spec.Command...), Args: append([]string(nil), wl.Spec.Args...),
		Env: wl.Spec.Env, SecretEnv: wl.Spec.SecretEnv, Resources: wl.Spec.Resources, RestartPolicy: wl.Spec.RestartPolicy,
		HealthCheck: wl.Spec.HealthCheck, Priority: wl.Spec.Priority, Cluster: wl.Spec.Cluster,
	}
}

func nodeAllocatable(n *v1.Node) v1.ResourceList {
	a := n.Status.Allocatable
	if a.IsZero() {
		a = n.Status.Capacity
	}
	return a
}

func twinCapacity(nodes []*v1.Node, allocs []*v1.Allocation, extraPending int) TwinCapacity {
	ready := map[string]bool{}
	var c TwinCapacity
	for _, n := range nodes {
		if n.Status.Phase != v1.NodeReady {
			continue
		}
		ready[n.Metadata.Name] = true
		c.ReadyNodes++
		cap := nodeAllocatable(n)
		c.CPUCapacityMilli += cap.CPU
		c.MemoryCapacityBytes += cap.Memory
	}
	scheduled := 0
	unplaced := extraPending
	for _, a := range allocs {
		if a.Status.Phase == v1.AllocPending && a.Spec.Node == "" {
			unplaced++
			continue
		}
		if a.Active() && ready[a.Spec.Node] {
			scheduled++
			c.CPUAllocatedMilli += a.Spec.Resources.Requests.CPU
			c.MemoryAllocatedBytes += a.Spec.Resources.Requests.Memory
		}
	}
	c.ScheduledAllocations = scheduled
	c.UnplacedAllocations = unplaced
	c.CPUAllocatedPercent = percentOf(c.CPUAllocatedMilli, c.CPUCapacityMilli)
	c.MemoryAllocatedPercent = percentOf(c.MemoryAllocatedBytes, c.MemoryCapacityBytes)
	return c
}

func percentOf(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return round1(100 * float64(part) / float64(total))
}

func findNode(nodes []*v1.Node, name string) *v1.Node {
	for _, n := range nodes {
		if n.Metadata.Name == name {
			return n
		}
	}
	return nil
}

func findWorkload(workloads []*v1.Workload, ns, name string) *v1.Workload {
	for _, w := range workloads {
		if w.Metadata.Namespace == ns && w.Metadata.Name == name {
			return w
		}
	}
	return nil
}

// Twin simulates hypothetical infrastructure changes against a copy of the
// current cluster state. It never mutates stored state.
func (e *Engine) Twin(ctx context.Context, req TwinRequest) (TwinResult, error) {
	now := e.now()
	origNodes, err := storage.Nodes.List(ctx, e.store, "")
	if err != nil {
		return TwinResult{}, err
	}
	origWorkloads, err := storage.Workloads.List(ctx, e.store, "")
	if err != nil {
		return TwinResult{}, err
	}
	origAllocs, err := storage.Allocations.List(ctx, e.store, "")
	if err != nil {
		return TwinResult{}, err
	}
	nodes, err := cloneJSON(origNodes)
	if err != nil {
		return TwinResult{}, err
	}
	workloads, err := cloneJSON(origWorkloads)
	if err != nil {
		return TwinResult{}, err
	}
	allocs, err := cloneJSON(origAllocs)
	if err != nil {
		return TwinResult{}, err
	}
	predicted := e.DemandForecast(ctx)

	res := TwinResult{
		SimulatedAt: now,
		Applied:     false,
		Before:      twinCapacity(origNodes, origAllocs, 0),
		Summary:     TwinSummary{Warnings: []string{}},
	}
	simulatedNodes := map[string]bool{}
	drainedNodes := map[string]bool{}
	createdAlloc := map[string]bool{}
	var descriptions []string

	for _, ch := range req.Changes {
		switch ch.Op {
		case "add-node":
			name := ch.Name
			if name == "" {
				name = ch.Node
			}
			if name == "" {
				return TwinResult{}, errors.New("add-node requires a name")
			}
			if findNode(nodes, name) != nil {
				return TwinResult{}, fmt.Errorf("add-node: node %q already exists", name)
			}
			capacity := v1.ResourceList{CPU: 4000, Memory: 4 << 30}
			if ch.Capacity != nil {
				capacity = *ch.Capacity
			}
			if capacity.CPU <= 0 || capacity.Memory <= 0 {
				return TwinResult{}, errors.New("add-node: capacity must have positive CPU and memory")
			}
			runtimes := ch.Runtimes
			if len(runtimes) == 0 {
				runtimes = []string{v1.RuntimeProcess}
			}
			phase := v1.NodeReady
			if ch.Deployed != nil && !*ch.Deployed {
				phase = v1.NodeNotReady
			}
			infos := make([]v1.RuntimeInfo, 0, len(runtimes))
			for _, r := range runtimes {
				if r != v1.RuntimeProcess && r != v1.RuntimeDocker {
					return TwinResult{}, fmt.Errorf("add-node: unknown runtime %q", r)
				}
				infos = append(infos, v1.RuntimeInfo{Name: r, Available: true, Version: "simulated"})
			}
			n := &v1.Node{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindNode},
				Metadata: v1.ObjectMeta{Name: name, Labels: ch.Labels, Annotations: map[string]string{"bowline.io/simulated": "true"}},
				Spec:     v1.NodeSpec{Cluster: v1.DefaultCluster, Labels: ch.Labels},
				Status: v1.NodeStatus{
					Phase: phase, Capacity: capacity, Allocatable: capacity, Runtimes: infos,
					HeartbeatAt: now, RegisteredAt: now, Message: "simulated node",
				},
			}
			nodes = append(nodes, n)
			simulatedNodes[name] = true
			descriptions = append(descriptions, fmt.Sprintf("add node %s (%dm CPU, %s memory, runtimes %s, phase %s)", name, capacity.CPU, humanBytes(capacity.Memory), strings.Join(runtimes, ","), phase))
		case "remove-node", "drain-node":
			name := ch.Node
			if name == "" {
				name = ch.Name
			}
			n := findNode(nodes, name)
			if n == nil {
				return TwinResult{}, fmt.Errorf("%s: node %q does not exist", ch.Op, name)
			}
			evicted := 0
			for _, a := range allocs {
				if a.Spec.Node == name && a.Active() {
					a.Spec.Node = ""
					a.Spec.ScheduledAt = nil
					a.Status.Phase = v1.AllocPending
					a.Status.Message = "evicted by simulated " + ch.Op
					evicted++
				}
			}
			res.Summary.EvictedAllocations += evicted
			if ch.Op == "remove-node" {
				for i, x := range nodes {
					if x.Metadata.Name == name {
						nodes = append(nodes[:i], nodes[i+1:]...)
						break
					}
				}
				descriptions = append(descriptions, fmt.Sprintf("remove node %s (%d active allocations evicted)", name, evicted))
			} else {
				n.Spec.Unschedulable = true
				n.Spec.CordonReason = "simulated drain"
				drainedNodes[name] = true
				descriptions = append(descriptions, fmt.Sprintf("drain node %s (%d active allocations evicted)", name, evicted))
			}
		case "undrain-node":
			name := ch.Node
			if name == "" {
				name = ch.Name
			}
			n := findNode(nodes, name)
			if n == nil {
				return TwinResult{}, fmt.Errorf("undrain-node: node %q does not exist", name)
			}
			n.Spec.Unschedulable = false
			n.Spec.CordonReason = ""
			delete(drainedNodes, name)
			descriptions = append(descriptions, "uncordon node "+name)
		case "scale-workload":
			ns := ch.Namespace
			if ns == "" {
				ns = v1.DefaultNamespace
			}
			if ch.Replicas == nil {
				return TwinResult{}, errors.New("scale-workload requires replicas")
			}
			if *ch.Replicas < 0 || *ch.Replicas > 1000 {
				return TwinResult{}, errors.New("scale-workload: replicas must be between 0 and 1000")
			}
			w := findWorkload(workloads, ns, ch.Name)
			if w == nil {
				return TwinResult{}, fmt.Errorf("scale-workload: workload %s/%s does not exist", ns, ch.Name)
			}
			created, removed := applyTwinScale(w, &allocs, *ch.Replicas, createdAlloc)
			res.Summary.CreatedAllocations += created
			res.Summary.RemovedAllocations += removed
			descriptions = append(descriptions, fmt.Sprintf("scale workload %s/%s to %d replicas (%d allocations added, %d removed)", ns, w.Metadata.Name, *ch.Replicas, created, removed))
		case "add-workload":
			if ch.Workload == nil {
				return TwinResult{}, errors.New("add-workload requires a workload manifest")
			}
			w, err := cloneJSON(ch.Workload)
			if err != nil {
				return TwinResult{}, err
			}
			if w.Metadata.Namespace == "" {
				w.Metadata.Namespace = ch.Namespace
			}
			if w.Metadata.Namespace == "" {
				w.Metadata.Namespace = v1.DefaultNamespace
			}
			if w.Metadata.Name == "" {
				return TwinResult{}, errors.New("add-workload: workload name is required")
			}
			if w.Spec.Runtime == "" {
				w.Spec.Runtime = v1.RuntimeProcess
			}
			if w.Spec.RestartPolicy == "" {
				w.Spec.RestartPolicy = v1.RestartAlways
			}
			if w.Spec.Replicas < 0 || w.Spec.Replicas > 1000 {
				return TwinResult{}, errors.New("add-workload: replicas must be between 0 and 1000")
			}
			if findWorkload(workloads, w.Metadata.Namespace, w.Metadata.Name) != nil {
				return TwinResult{}, fmt.Errorf("add-workload: workload %s/%s already exists", w.Metadata.Namespace, w.Metadata.Name)
			}
			w.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindWorkload}
			workloads = append(workloads, w)
			created, _ := applyTwinScale(w, &allocs, w.Spec.Replicas, createdAlloc)
			res.Summary.CreatedAllocations += created
			descriptions = append(descriptions, fmt.Sprintf("add workload %s/%s with %d replicas (%d pending allocations)", w.Metadata.Namespace, w.Metadata.Name, w.Spec.Replicas, created))
		default:
			return TwinResult{}, fmt.Errorf("unknown change op %q", ch.Op)
		}
	}
	res.Changes = descriptions

	// Simulate placement for pending allocations (existing, evicted, scaled).
	wlMap := map[string]*v1.Workload{}
	for _, w := range workloads {
		wlMap[w.Metadata.Namespace+"/"+w.Metadata.Name] = w
	}
	var pending []*v1.Allocation
	for _, a := range allocs {
		if a.Status.Phase == v1.AllocPending && (a.Spec.Node == "" || findNode(nodes, a.Spec.Node) == nil) {
			a.Spec.Node = ""
			pending = append(pending, a)
		}
	}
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
	for _, a := range pending {
		w := wlMap[a.Metadata.Namespace+"/"+a.Spec.Workload]
		if w == nil {
			continue
		}
		outcome := scheduler.Schedule(scheduler.Input{
			Now: now, Nodes: nodes, Allocations: allocs, Workload: w, Allocation: a, PredictedDemand: predicted,
		})
		p := TwinPlacement{Allocation: a.Metadata.Name, Workload: a.Spec.Workload, Namespace: a.Metadata.Namespace, Created: createdAlloc[a.Metadata.Namespace+"/"+a.Metadata.Name]}
		if outcome.Scheduled {
			p.Scheduled = true
			p.Node = outcome.Node
			p.Reason = outcome.Reason
			a.Spec.Node = outcome.Node
			a.Status.Phase = v1.AllocScheduled
			res.Summary.Placed++
		} else {
			p.Reason = outcome.Reason
			res.Summary.Unscheduled++
		}
		res.Placement = append(res.Placement, p)
	}

	// Aggregate after-state.
	beforeAbsent := map[string]bool{}
	for _, n := range origNodes {
		beforeAbsent[n.Metadata.Name] = true
	}
	var afterNodes []*v1.Node
	for _, n := range nodes {
		if n.Status.Phase == v1.NodeReady {
			afterNodes = append(afterNodes, n)
		}
	}
	res.After = twinCapacity(nodes, allocs, 0)
	res.After.UnplacedAllocations = res.Summary.Unscheduled

	// Node projections.
	sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].Metadata.Name < nodes[j].Metadata.Name })
	for _, n := range nodes {
		cap := nodeAllocatable(n)
		var allocated v1.ResourceList
		count := 0
		for _, a := range allocs {
			if a.Spec.Node == n.Metadata.Name && a.Active() {
				allocated = allocated.Add(a.Spec.Resources.Requests)
				count++
			}
		}
		proj := TwinNodeProjection{
			Node: n.Metadata.Name, Simulated: simulatedNodes[n.Metadata.Name], Phase: n.Status.Phase,
			CPUCapacityMilli: cap.CPU, CPUAllocatedMilli: allocated.CPU,
			MemoryCapacityBytes: cap.Memory, MemoryAllocatedBytes: allocated.Memory,
			CPUAllocatedPercent: percentOf(allocated.CPU, cap.CPU), MemoryAllocatedPercent: percentOf(allocated.Memory, cap.Memory),
			Allocations: count,
		}
		switch {
		case simulatedNodes[n.Metadata.Name]:
			proj.Change = "added"
		case drainedNodes[n.Metadata.Name]:
			proj.Change = "drained"
		case n.Spec.Unschedulable:
			proj.Change = "cordoned"
		}
		res.Nodes = append(res.Nodes, proj)
	}

	// Warnings and advice.
	if res.Summary.Unscheduled > 0 {
		res.Summary.Warnings = append(res.Summary.Warnings, fmt.Sprintf("%d replica(s) cannot be placed after the change; check the placement reasons", res.Summary.Unscheduled))
	}
	if res.After.ReadyNodes == 0 {
		res.Summary.Warnings = append(res.Summary.Warnings, "no ready nodes would remain after the change")
	}
	if res.After.CPUAllocatedPercent > 90 {
		res.Summary.Warnings = append(res.Summary.Warnings, fmt.Sprintf("scheduled CPU allocation would reach %.0f%% of capacity (above 90%%)", res.After.CPUAllocatedPercent))
	}
	if res.After.MemoryAllocatedPercent > 90 {
		res.Summary.Warnings = append(res.Summary.Warnings, fmt.Sprintf("scheduled memory allocation would reach %.0f%% of capacity (above 90%%)", res.After.MemoryAllocatedPercent))
	}
	// Redundancy check: all replicas of a workload on one node.
	type wlState struct {
		total int
		on    map[string]int
	}
	states := map[string]*wlState{}
	for _, a := range allocs {
		if !a.Active() {
			continue
		}
		w := wlMap[a.Metadata.Namespace+"/"+a.Spec.Workload]
		if w == nil || w.Spec.Replicas <= 1 {
			continue
		}
		key := a.Metadata.Namespace + "/" + a.Spec.Workload
		st := states[key]
		if st == nil {
			st = &wlState{on: map[string]int{}}
			states[key] = st
		}
		st.total++
		if a.Spec.Node != "" {
			st.on[a.Spec.Node]++
		}
	}
	var stateKeys []string
	for k := range states {
		stateKeys = append(stateKeys, k)
	}
	sort.Strings(stateKeys)
	for _, k := range stateKeys {
		st := states[k]
		for node, c := range st.on {
			if c == st.total && st.total > 1 {
				res.Summary.Warnings = append(res.Summary.Warnings, fmt.Sprintf("workload %s would run all %d scheduled replicas on node %s (no node-level redundancy)", k, c, node))
			}
		}
	}
	_ = beforeAbsent

	res.Assumptions = []string{
		"No change is applied to the cluster; the result is a projection only.",
		"Placement uses the current scheduler (hard filters and strategy) and declared resource requests.",
		"Added nodes have no reported usage; allocation percentages are requests divided by allocatable capacity.",
		"Existing running allocations stay where they are; only pending, evicted and new replicas are placed.",
	}
	res.Uncertainty = "This simulation assumes the current cluster state, scheduler policy and requests. Real runtime usage, future workload changes and agent failures can change the outcome."
	return res, nil
}

// applyTwinScale adjusts the working allocation list to the desired replica
// count and returns the number of created and removed allocations.
func applyTwinScale(w *v1.Workload, allocs *[]*v1.Allocation, desired int32, created map[string]bool) (int, int) {
	now := time.Now().UTC()
	removed := 0
	kept := (*allocs)[:0:0]
	slots := map[int32]bool{}
	for _, a := range *allocs {
		if a.Metadata.Namespace == w.Metadata.Namespace && a.Spec.Workload == w.Metadata.Name {
			if a.Spec.Replica >= desired {
				removed++
				continue
			}
			if slots[a.Spec.Replica] {
				removed++
				continue
			}
			slots[a.Spec.Replica] = true
		}
		kept = append(kept, a)
	}
	*allocs = kept
	createdCount := 0
	for slot := int32(0); slot < desired; slot++ {
		if slots[slot] {
			continue
		}
		name := twinAllocationName(w.Metadata.Name, slot)
		// Drop a stale allocation with the same name (for example a terminal
		// allocation outside the desired slots) before creating the new one.
		filtered := (*allocs)[:0:0]
		for _, a := range *allocs {
			if a.Metadata.Namespace == w.Metadata.Namespace && a.Metadata.Name == name {
				continue
			}
			filtered = append(filtered, a)
		}
		*allocs = filtered
		a := &v1.Allocation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAllocation},
			Metadata: v1.ObjectMeta{Name: name, Namespace: w.Metadata.Namespace, CreatedAt: now},
			Spec:     twinAllocationSpec(w, slot),
			Status:   v1.AllocationStatus{Phase: v1.AllocPending, Message: "simulated"},
		}
		*allocs = append(*allocs, a)
		created[w.Metadata.Namespace+"/"+name] = true
		createdCount++
	}
	return createdCount, removed
}
