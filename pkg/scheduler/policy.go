package scheduler

// PolicyDescription documents the scheduler's hard filters and scoring
// weights for the API and the web dashboard.
type PolicyDescription struct {
	Strategies []StrategyDescription         `json:"strategies"`
	Filters    []string                      `json:"filters"`
	Weights    map[string]map[string]float64 `json:"weights"`
	TieBreak   string                        `json:"tieBreak"`
}

// StrategyDescription describes one scheduling strategy.
type StrategyDescription struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Describe returns the current scheduling policy.
func Describe() PolicyDescription {
	return PolicyDescription{
		Strategies: []StrategyDescription{
			{Name: "balanced", Description: "Spreads replicas across nodes and prefers the node with the most free capacity in its tightest resource. Default."},
			{Name: "binpack", Description: "Packs replicas onto the most utilized node that fits, to keep other nodes free for larger workloads."},
		},
		Filters: []string{
			"node must be Ready and not cordoned (spec.unschedulable)",
			"node must have the allocation's runtime available",
			"spec.nodeSelector must match node labels",
			"spec.affinity.nodeAffinity.required must match node labels",
			"node allocatable minus active requests must satisfy the allocation's requests (CPU, memory, GPU)",
			"spec.affinity.antiAffinity.required forbids two replicas of one workload in the same topology domain",
		},
		Weights: map[string]map[string]float64{
			"balanced": {"headroom": weightHeadroom, "fragmentation": weightFrag, "replicaSpread": weightSpread, "preferredNodeAffinity": weightAffinity},
			"binpack":  {"packing": weightPack, "fragmentation": weightFrag, "replicaSpread": weightSpreadPack, "preferredNodeAffinity": weightAffinity},
		},
		TieBreak: "higher score first; if scores are equal, lower node name wins",
	}
}
