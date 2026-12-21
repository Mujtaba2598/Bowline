package intelligence

import (
	"fmt"
	"sort"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// Hypothesis is one possible cause of a problem. Confidence is an estimate,
// not a confirmed diagnosis.
type Hypothesis struct {
	Cause      string        `json:"cause"`
	Detail     string        `json:"detail"`
	Confidence float64       `json:"confidence"`
	Evidence   []v1.Evidence `json:"evidence"`
}

// DiagnoseAllocationFailure lists possible causes for a failed allocation
// using its failure record, exit code, node state and restart count.
func DiagnoseAllocationFailure(a *v1.Allocation, node *v1.Node, now time.Time) []Hypothesis {
	var out []Hypothesis
	reason := a.Status.FailureReason
	if reason == "" && a.Status.LastFailure != nil {
		reason = a.Status.LastFailure.Reason
	}
	code := -1
	if a.Status.ExitCode != nil {
		code = *a.Status.ExitCode
	} else if a.Status.LastFailure != nil && a.Status.LastFailure.ExitCode != nil {
		code = *a.Status.LastFailure.ExitCode
	}
	nodeInfo := func() []v1.Evidence {
		if node == nil {
			return nil
		}
		return []v1.Evidence{{
			Source: "node-health", Metric: "usage",
			Value:  fmt.Sprintf("cpu=%.0f%% memory=%.0f%% phase=%s", node.Status.Usage.CPUPercent, node.Status.Usage.MemoryPercent, node.Status.Phase),
			Detail: fmt.Sprintf("node %s last heartbeat %s", node.Metadata.Name, node.Status.HeartbeatAt.Format(time.RFC3339)),
		}}
	}

	add := func(cause, detail string, confidence float64, ev ...v1.Evidence) {
		out = append(out, Hypothesis{Cause: cause, Detail: detail, Confidence: Round2(confidence), Evidence: ev})
	}

	switch {
	case reason == "NodeLost":
		add("node became unreachable", "the agent stopped sending heartbeats, so the node controller marked the allocation Lost; the workload state on the node is unknown", 0.95,
			v1.Evidence{Source: "allocation", Metric: "failureReason", Value: reason, Detail: "node stopped reporting heartbeats"})
		if node != nil {
			add("agent process stopped or network partition", fmt.Sprintf("node %s was last seen at %s", node.Metadata.Name, node.Status.HeartbeatAt.Format(time.RFC3339)), 0.7, nodeInfo()...)
		}
	case reason == "StartError":
		add("runtime failed to start the workload", "the runtime returned an error during start; common causes are a missing executable, an image pull failure or an unavailable daemon", 0.8,
			v1.Evidence{Source: "allocation", Metric: "message", Value: truncate(a.Status.Message, 200), Detail: "start error reported by the agent"})
	case reason == "ProcessExited":
		add("process exited before its exit code was recorded", "the agent restarted or crashed while the process was running, so the exit code is unknown", 0.6,
			v1.Evidence{Source: "allocation", Metric: "failureReason", Value: reason})
	case reason == "HealthCheckFailed":
		add("workload failed its health check", "the runtime was running but the health check did not pass; the workload may be hung or misconfigured", 0.75,
			v1.Evidence{Source: "allocation", Metric: "health", Value: a.Status.Health})
	case reason == "OOMKilled":
		add("workload exceeded its memory limit", "the runtime reported an out-of-memory kill; raise the memory limit or reduce usage", 0.9,
			v1.Evidence{Source: "allocation", Metric: "failureReason", Value: reason})
		if node != nil && node.Status.Usage.MemoryPercent > 85 {
			add("node memory pressure", fmt.Sprintf("node %s reports %.0f%% memory usage", node.Metadata.Name, node.Status.Usage.MemoryPercent), 0.6, nodeInfo()...)
		}
	}

	switch code {
	case 137:
		if node != nil && node.Status.Usage.MemoryPercent >= 85 {
			add("out-of-memory kill (SIGKILL, exit code 137)", fmt.Sprintf("exit code 137 and node %s reports %.0f%% memory usage; the kernel or an external killer may have killed the process", node.Metadata.Name, node.Status.Usage.MemoryPercent), 0.7,
				v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "137"}, v1.Evidence{Source: "node-health", Metric: "memoryPercent", Value: fmt.Sprintf("%.0f%%", node.Status.Usage.MemoryPercent)})
		} else {
			add("process killed by SIGKILL (exit code 137)", "the process was killed; possible reasons are a memory limit, an operator action or the OOM killer", 0.6,
				v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "137"})
		}
	case 143:
		add("process terminated by SIGTERM (exit code 143)", "the process received SIGTERM, for example during a stop, scale-down or node shutdown", 0.75,
			v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "143"})
	case 127:
		add("command not found (exit code 127)", "the shell could not find the configured command; check spec.command and the image or PATH", 0.85,
			v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "127"})
	case 126:
		add("command not executable (exit code 126)", "the command exists but cannot be executed; check permissions and the interpreter", 0.8,
			v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "126"})
	case 1:
		add("application exited with a generic error (exit code 1)", "the workload reported a failure; read its logs for the application error", 0.5,
			v1.Evidence{Source: "allocation", Metric: "exitCode", Value: "1"})
	}
	if max(a.Status.RestartCount, a.Spec.RestartCount) >= 3 {
		add("repeated failure loop", fmt.Sprintf("the allocation restarted %d times; a persistent configuration or application fault is likely", max(a.Status.RestartCount, a.Spec.RestartCount)), 0.65,
			v1.Evidence{Source: "allocation", Metric: "restartCount", Value: fmt.Sprintf("%d", max(a.Status.RestartCount, a.Spec.RestartCount))})
	}
	// Add log-based evidence hints for common messages.
	if code == 137 || reason == "OOMKilled" {
		// Already covered above.
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Confidence > out[j].Confidence })
	if len(out) == 0 {
		add("cause not determined", "no known failure signature matched; inspect allocation logs and node events", 0.2,
			v1.Evidence{Source: "allocation", Metric: "phase", Value: a.Status.Phase})
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Round2 rounds to two decimal places.
func Round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

// IncidentSummary is a correlated view of a workload problem.
type IncidentSummary struct {
	Workload    string       `json:"workload"`
	Namespace   string       `json:"namespace"`
	Phase       string       `json:"phase"`
	GeneratedAt time.Time    `json:"generatedAt"`
	Facts       []string     `json:"facts"`
	Timeline    []string     `json:"timeline"`
	Hypotheses  []Hypothesis `json:"hypotheses"`
	Uncertainty string       `json:"uncertainty"`
}

// SummarizeIncident correlates workload state, allocation failures, node
// health and recent events into a short incident summary. Statements are
// facts (observed) or hypotheses (estimated), never confirmed causes.
func SummarizeIncident(w *v1.Workload, allocs []*v1.Allocation, nodes []*v1.Node, events []v1.Event, now time.Time) IncidentSummary {
	sum := IncidentSummary{
		Workload:    w.Metadata.Name,
		Namespace:   w.Metadata.Namespace,
		Phase:       w.Status.Phase,
		GeneratedAt: now,
	}
	nodeByName := map[string]*v1.Node{}
	for _, n := range nodes {
		nodeByName[n.Metadata.Name] = n
	}
	var mine []*v1.Allocation
	for _, a := range allocs {
		if a.Spec.Workload == w.Metadata.Name && a.Metadata.Namespace == w.Metadata.Namespace {
			mine = append(mine, a)
		}
	}
	sum.Facts = append(sum.Facts, fmt.Sprintf("workload is in phase %s: %s", w.Status.Phase, w.Status.Message))
	sum.Facts = append(sum.Facts, fmt.Sprintf("desired replicas %d, running %d, ready %d, pending %d, failed %d, total restarts %d",
		w.Spec.Replicas, w.Status.RunningReplicas, w.Status.ReadyReplicas, w.Status.PendingReplicas, w.Status.FailedReplicas, w.Status.RestartsTotal))

	// Timeline from events about this workload or its allocations.
	allocKeys := map[string]bool{}
	for _, a := range mine {
		allocKeys[a.Metadata.Namespace+"/"+a.Metadata.Name] = true
	}
	var timeline []string
	for _, ev := range events {
		relevant := (ev.Kind == v1.KindWorkload && ev.Name == w.Metadata.Name) ||
			(ev.Kind == v1.KindAllocation && ev.Namespace == w.Metadata.Namespace && allocKeys[ev.Namespace+"/"+ev.Name])
		if !relevant {
			continue
		}
		if now.Sub(ev.Timestamp) > 24*time.Hour {
			continue
		}
		line := fmt.Sprintf("%s  %s  %s: %s", ev.Timestamp.UTC().Format("15:04:05"), ev.Type, ev.Reason, ev.Message)
		timeline = append(timeline, line)
	}
	sort.Strings(timeline)
	if len(timeline) > 40 {
		timeline = timeline[len(timeline)-40:]
	}
	sum.Timeline = timeline

	// Hypotheses from failed allocations, newest first.
	var failed []*v1.Allocation
	for _, a := range mine {
		if a.Status.Phase == v1.AllocFailed || a.Status.Phase == v1.AllocLost {
			failed = append(failed, a)
		}
	}
	sort.SliceStable(failed, func(i, j int) bool {
		return failureTime(failed[i]).After(failureTime(failed[j]))
	})
	seen := map[string]bool{}
	for _, a := range failed {
		var node *v1.Node
		if a.Spec.Node != "" {
			node = nodeByName[a.Spec.Node]
		}
		for _, h := range DiagnoseAllocationFailure(a, node, now) {
			key := h.Cause
			if seen[key] {
				continue
			}
			seen[key] = true
			sum.Hypotheses = append(sum.Hypotheses, h)
			if len(sum.Hypotheses) >= 6 {
				break
			}
		}
	}
	// Pending allocations may be unschedulable: include the scheduler's
	// latest decision reason if present in events.
	for _, a := range mine {
		if a.Status.Phase == v1.AllocPending {
			for _, ev := range events {
				if ev.Kind == v1.KindAllocation && ev.Name == a.Metadata.Name && ev.Reason == "Unschedulable" {
					sum.Hypotheses = append(sum.Hypotheses, Hypothesis{
						Cause: "allocation cannot be placed", Detail: ev.Message, Confidence: 0.9,
						Evidence: []v1.Evidence{{Source: "scheduler", Metric: "unschedulable", Value: a.Metadata.Name, Detail: ev.Message}},
					})
					break
				}
			}
		}
	}
	if len(sum.Hypotheses) == 0 {
		sum.Hypotheses = []Hypothesis{{Cause: "no failure signature found", Detail: "the workload has no failed allocations; check events and logs if behavior is unexpected", Confidence: 0.2}}
	}
	sum.Uncertainty = "Hypotheses come from failure reasons, exit codes, node health and scheduler events. They are estimates, not confirmed root causes. Logs are not analyzed here."
	return sum
}

func failureTime(a *v1.Allocation) time.Time {
	if a.Status.LastFailure != nil {
		return a.Status.LastFailure.OccurredAt
	}
	if a.Status.FinishedAt != nil {
		return *a.Status.FinishedAt
	}
	return a.Metadata.UpdatedAt
}
