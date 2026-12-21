// Package automation implements Bowline's autonomous operations engine.
//
// Controllers always reconcile base desired state (replica counts, restart
// policies, node health). The automation engine adds operator-governed
// recovery on top: it detects operational problems, applies policies that
// bound what may run automatically, requires approval for high-impact actions,
// and records every action with its decision reasoning.
package automation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/internal/telemetry"
)

const (
	// cooldown prevents repeated actions on the same target.
	cooldownAuto = 15 * time.Minute
	// failureCooldown allows a retry sooner after a failed action.
	failureCooldown = 2 * time.Minute
	// faultWindow is the window used to count allocation failures.
	faultWindow = 15 * time.Minute
)

// Engine evaluates automation policies and executes approved actions.
type Engine struct {
	store   *storage.Store
	bus     *eventbus.Bus
	metrics *telemetry.Metrics
	log     *slog.Logger
	now     func() time.Time

	// Interval is the evaluation period.
	Interval time.Duration

	mu               sync.RWMutex
	lastEval         time.Time
	lastError        string
	actionsLastHour  int
	pendingApprovals int
}

// New creates an automation engine.
func New(store *storage.Store, bus *eventbus.Bus, metrics *telemetry.Metrics, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{store: store, bus: bus, metrics: metrics, log: logger, now: time.Now, Interval: 5 * time.Second}
}

// Health describes engine state.
type Health struct {
	LastEvaluatedAt           *time.Time `json:"lastEvaluatedAt,omitempty"`
	LastError                 string     `json:"lastError,omitempty"`
	ActionsLastHour           int        `json:"actionsLastHour"`
	PendingApprovals          int        `json:"pendingApprovals"`
	EnabledPolicies           int        `json:"enabledPolicies"`
	EvaluationIntervalSeconds float64    `json:"evaluationIntervalSeconds"`
}

// Health returns a snapshot of engine state.
func (e *Engine) Health(ctx context.Context) Health {
	pols, _ := storage.AutomationPolicies.List(ctx, e.store, "")
	enabled := 0
	for _, p := range pols {
		if p.Spec.Enabled {
			enabled++
		}
	}
	e.mu.RLock()
	h := Health{LastEvaluatedAt: nil, LastError: e.lastError, ActionsLastHour: e.actionsLastHour, PendingApprovals: e.pendingApprovals, EnabledPolicies: enabled, EvaluationIntervalSeconds: e.Interval.Seconds()}
	if !e.lastEval.IsZero() {
		t := e.lastEval
		h.LastEvaluatedAt = &t
	}
	e.mu.RUnlock()
	return h
}

// Run evaluates policies every Interval until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	e.evalLogged(ctx)
	ticker := time.NewTicker(e.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.evalLogged(ctx)
		}
	}
}

func (e *Engine) evalLogged(ctx context.Context) {
	err := e.Evaluate(ctx)
	e.mu.Lock()
	e.lastEval = e.now()
	if err != nil {
		e.lastError = err.Error()
	} else {
		e.lastError = ""
	}
	e.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		e.log.Warn("automation evaluation failed", "error", err)
	}
}

// RecordDecision is the explanation for one autonomous action.
type RecordDecision struct {
	Policy          string
	Action          string
	Mode            string // automatic | approval | observe
	TargetKind      string
	TargetNamespace string
	TargetName      string
	Trigger         string
	Observed        string
	Decision        string
	Rationale       string
	Evidence        []v1.Evidence
	Confidence      float64
	Uncertainty     string
	ExpectedOutcome string
	Parameters      map[string]any
}

type candidate struct {
	action  string
	kind    string
	ns      string
	name    string
	trigger string
	reason  string
	params  map[string]any
	rec     v1.DecisionRecord
}

func actionHash(action, kind, ns, name string) string {
	sum := sha256.Sum256([]byte(action + "|" + kind + "|" + ns + "|" + name))
	return hex.EncodeToString(sum[:])[:8]
}

func inMaintenance(p *v1.AutomationPolicySpec, now time.Time) bool {
	if len(p.MaintenanceWindows) == 0 {
		return true // no restriction
	}
	now = now.UTC()
	weekday := now.Weekday().String()[:3]
	minute := now.Hour()*60 + now.Minute()
	for _, w := range p.MaintenanceWindows {
		if len(w.Days) > 0 {
			ok := false
			for _, d := range w.Days {
				if d == weekday {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
		}
		start, ok1 := parseClock(w.StartUTC)
		end, ok2 := parseClock(w.EndUTC)
		if !ok1 || !ok2 {
			continue
		}
		if start <= end {
			if minute >= start && minute < end {
				return true
			}
		} else {
			// Window crosses midnight.
			if minute >= start || minute < end {
				return true
			}
		}
	}
	return false
}

func parseClock(s string) (int, bool) {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Evaluate runs one detection and policy cycle.
func (e *Engine) Evaluate(ctx context.Context) error {
	now := e.now()
	policies, err := storage.AutomationPolicies.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	var enabled []*v1.AutomationPolicy
	for _, p := range policies {
		if p.Spec.Enabled {
			enabled = append(enabled, p)
		}
	}
	sort.Slice(enabled, func(i, j int) bool { return enabled[i].Metadata.Name < enabled[j].Metadata.Name })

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
	actions, err := storage.AutomationActions.List(ctx, e.store, "")
	if err != nil {
		return err
	}
	approvals, err := storage.Approvals.List(ctx, e.store, "")
	if err != nil {
		return err
	}

	// Rate limiting: count executed actions in the last hour and pending approvals.
	executedLastHour := 0
	lastExecute := map[string]time.Time{}
	lastAny := map[string]time.Time{}
	lastFailed := map[string]time.Time{}
	for _, a := range actions {
		key := a.Spec.Action + "|" + a.Spec.TargetKind + "|" + a.Spec.TargetNamespace + "|" + a.Spec.TargetName
		if a.Status.ExecutedAt != nil {
			at := *a.Status.ExecutedAt
			lastAny[key] = at
			lastExecute[key] = at
			if now.Sub(at) <= time.Hour {
				executedLastHour++
			}
		} else {
			created := a.Metadata.CreatedAt
			lastAny[key] = created
		}
		if a.Status.State == "failed" {
			lastFailed[key] = a.Metadata.CreatedAt
		}
	}
	pendingApprovals := 0
	for _, ap := range approvals {
		if ap.Status.State == v1.ApprovalPending {
			pendingApprovals++
		}
	}
	e.mu.Lock()
	e.actionsLastHour = executedLastHour
	e.pendingApprovals = pendingApprovals
	e.mu.Unlock()

	if len(enabled) == 0 {
		return nil
	}

	// --- Disabled workloads? No: detections run over all resources. ---
	var candidates []candidate
	wlByKey := map[string]*v1.Workload{}
	for _, w := range workloads {
		wlByKey[w.Metadata.Namespace+"/"+w.Metadata.Name] = w
	}

	// 1. Allocations failed under a Never restart policy: rescheduling is an
	// operator decision by default.
	for _, a := range allocs {
		if a.Status.Phase != v1.AllocFailed && a.Status.Phase != v1.AllocLost {
			continue
		}
		policy := a.Spec.RestartPolicy
		if policy == "" {
			policy = v1.RestartAlways
		}
		if policy != v1.RestartNever {
			continue
		}
		failedAt := a.Metadata.UpdatedAt
		code := ""
		reason := a.Status.FailureReason
		if a.Status.LastFailure != nil {
			failedAt = a.Status.LastFailure.OccurredAt
			reason = a.Status.LastFailure.Reason
			if a.Status.LastFailure.ExitCode != nil {
				code = fmt.Sprintf(", exit code %d", *a.Status.LastFailure.ExitCode)
			}
		}
		if now.Sub(failedAt) < 10*time.Second {
			continue
		}
		if _, ok := wlByKey[a.Metadata.Namespace+"/"+a.Spec.Workload]; !ok {
			continue
		}
		candidates = append(candidates, candidate{
			action: v1.ActionRescheduleAllocation, kind: v1.KindAllocation, ns: a.Metadata.Namespace, name: a.Metadata.Name,
			trigger: "allocation-failed-never-restart", params: map[string]any{"allocation": a.Metadata.Name},
			rec: v1.DecisionRecord{
				Observed:  fmt.Sprintf("allocation %s is %s (%s%s) and its restart policy is Never, so controllers will not restart it", a.Metadata.Name, a.Status.Phase, reason, code),
				Decision:  "Reschedule the allocation by returning it to the scheduling queue.",
				Rationale: "The workload uses restartPolicy Never. Returning the allocation to Pending re-runs it on a node that passes current constraints, while still respecting the operator's policy for automatic vs approved actions.",
				Evidence: []v1.Evidence{
					{Source: "allocation", Metric: "phase", Value: a.Status.Phase},
					{Source: "allocation", Metric: "failureReason", Value: reason},
					{Source: "allocation", Metric: "restartPolicy", Value: policy},
				},
				Confidence:      0.8,
				Uncertainty:     "The underlying cause of the failure may persist; rescheduling can fail again.",
				ExpectedOutcome: "The allocation is scheduled again and reports a new status.",
			},
		})
	}

	// 2. NotReady nodes → propose cordoning (quarantine).
	for _, n := range nodes {
		if n.Status.Phase != v1.NodeNotReady || n.Spec.Unschedulable {
			continue
		}
		lastBeat := n.Status.HeartbeatAt
		if lastBeat.IsZero() {
			lastBeat = n.Status.RegisteredAt
		}
		age := now.Sub(lastBeat).Round(time.Second)
		candidates = append(candidates, candidate{
			action: v1.ActionCordonNode, kind: v1.KindNode, name: n.Metadata.Name, trigger: "node-unhealthy",
			params: map[string]any{"node": n.Metadata.Name},
			rec: v1.DecisionRecord{
				Observed:  fmt.Sprintf("node %s has been NotReady for %s; last agent heartbeat %s ago", n.Metadata.Name, age, age),
				Decision:  "Cordon the node so new allocations are not placed on it.",
				Rationale: "A node that stopped reporting heartbeats is unsafe for placement. Cordoning keeps the node out of scheduling until an operator verifies it and uncordons it.",
				Evidence: []v1.Evidence{
					{Source: "node-health", Metric: "phase", Value: n.Status.Phase},
					{Source: "node-health", Metric: "heartbeatAgeSeconds", Value: fmt.Sprintf("%.0f", age.Seconds())},
				},
				Confidence:      0.9,
				Uncertainty:     "The node may recover on its own with its existing allocations intact; cordoning is a precaution, not a diagnosis.",
				ExpectedOutcome: "No new allocations are placed on the node until it is uncordoned.",
			},
		})
	}

	// 3. Node resource pressure → propose drain (requires approval by default).
	for _, n := range nodes {
		if n.Status.Phase != v1.NodeReady || n.Spec.Unschedulable || n.Status.AllocCount == 0 {
			continue
		}
		pressure := n.Status.Usage.CPUPercent
		metric := "cpuPercent"
		if n.Status.Usage.MemoryPercent > pressure {
			pressure = n.Status.Usage.MemoryPercent
			metric = "memoryPercent"
		}
		if pressure < 90 {
			continue
		}
		candidates = append(candidates, candidate{
			action: v1.ActionDrainNode, kind: v1.KindNode, name: n.Metadata.Name, trigger: "node-resource-pressure",
			params: map[string]any{"node": n.Metadata.Name},
			rec: v1.DecisionRecord{
				Observed:  fmt.Sprintf("node %s reports %.0f%% %s usage with %d active allocation(s)", n.Metadata.Name, pressure, strings.TrimSuffix(metric, "Percent"), n.Status.AllocCount),
				Decision:  "Drain the node: cordon it and move its allocations back to the scheduling queue.",
				Rationale: "High resource pressure on a node can cause restarts and out-of-memory kills. Draining moves the workload to nodes with free capacity.",
				Evidence: []v1.Evidence{
					{Source: "node-health", Metric: metric, Value: fmt.Sprintf("%.0f%%", pressure)},
					{Source: "node-health", Metric: "allocations", Value: fmt.Sprintf("%d", n.Status.AllocCount)},
				},
				Confidence:      0.75,
				Uncertainty:     "Usage is the latest agent sample. Draining itself causes a restart of every replica on the node and may be unnecessary for a short spike.",
				ExpectedOutcome: "Allocations are rescheduled on other ready nodes and the node stops receiving new work.",
			},
		})
	}

	// 4. Workload crash loops → propose a workload restart.
	for _, w := range workloads {
		failures := 0
		var allocNames []string
		for _, a := range allocs {
			if a.Metadata.Namespace != w.Metadata.Namespace || a.Spec.Workload != w.Metadata.Name {
				continue
			}
			if a.Status.LastFailure != nil && now.Sub(a.Status.LastFailure.OccurredAt) <= faultWindow {
				failures++
				allocNames = append(allocNames, a.Metadata.Name)
			}
		}
		threshold := 3
		for _, p := range enabled {
			if p.Spec.FailureThreshold > 0 {
				threshold = p.Spec.FailureThreshold
				break
			}
		}
		if failures < threshold {
			continue
		}
		candidates = append(candidates, candidate{
			action: v1.ActionRestartWorkload, kind: v1.KindWorkload, ns: w.Metadata.Namespace, name: w.Metadata.Name,
			trigger: "workload-crash-loop", params: map[string]any{"workload": w.Metadata.Name},
			rec: v1.DecisionRecord{
				Observed:  fmt.Sprintf("workload %s had %d allocation failures in the last %s (%s); phase %s", w.Metadata.Name, failures, faultWindow, strings.Join(allocNames, ", "), w.Status.Phase),
				Decision:  "Restart all allocations of the workload.",
				Rationale: "A high failure rate suggests a stuck process or bad runtime state. Restarting every replica replaces the failed instances. This action requires approval by default because it interrupts all replicas.",
				Evidence: []v1.Evidence{
					{Source: "allocations", Metric: "failuresInWindow", Value: fmt.Sprintf("%d", failures)},
					{Source: "workload", Metric: "phase", Value: w.Status.Phase},
					{Source: "workload", Metric: "restartsTotal", Value: fmt.Sprintf("%d", w.Status.RestartsTotal)},
				},
				Confidence:      0.65,
				Uncertainty:     "A restart fixes transient state only. The intelligence subsystem's incident summary lists possible root causes; if the cause persists, the loop continues.",
				ExpectedOutcome: "All replicas restart and their failure history resets.",
			},
		})
	}

	if len(candidates) == 0 {
		return e.updatePolicyStatus(ctx, enabled, now, executedLastHour, pendingApprovals, false)
	}

	processed := 0
	inMaintAny := false
	lastActionAt := map[string]time.Time{}
	for _, c := range candidates {
		// Pick the first enabled policy that allows this action and covers the
		// target namespace.
		var pol *v1.AutomationPolicy
		for _, p := range enabled {
			if !contains(p.Spec.AllowedActions, c.action) {
				continue
			}
			if c.ns != "" && contains(p.Spec.ExcludedNamespaces, c.ns) {
				continue
			}
			pol = p
			break
		}
		if pol == nil {
			continue
		}
		// Cooldown on the same target.
		key := c.action + "|" + c.kind + "|" + c.ns + "|" + c.name
		if t, ok := lastFailed[key]; ok && now.Sub(t) < failureCooldown {
			continue
		}
		if t, ok := lastAny[key]; ok && now.Sub(t) < cooldownAuto {
			continue
		}
		// If an approval is already pending for this target and action, skip.
		dupApproval := false
		for _, ap := range approvals {
			if ap.Status.State == v1.ApprovalPending && ap.Spec.Action == c.action && ap.Spec.TargetName == c.name && ap.Spec.TargetNamespace == c.ns {
				dupApproval = true
				break
			}
		}
		if dupApproval {
			continue
		}

		needApproval := contains(pol.Spec.RequireApprovalFor, c.action)
		maint := inMaintenance(&pol.Spec, now)
		if maint {
			inMaintAny = true
		}
		mode := "automatic"
		state := "executed"
		if pol.Spec.Mode == v1.PolicyModeObserve {
			mode = "observe"
			state = "observed"
		} else if needApproval {
			mode = "approval"
			state = v1.ApprovalPending
		} else {
			if !maint {
				// Automatic actions run only inside configured maintenance
				// windows when windows are set.
				continue
			}
			if pol.Spec.MaxActionsPerHour > 0 && executedLastHour >= pol.Spec.MaxActionsPerHour {
				if e.bus != nil {
					e.bus.Emit(ctx, &v1.Event{Type: v1.EventWarning, Reason: "AutomationRateLimited", Severity: v1.SeverityWarning, Source: "automation",
						Message: fmt.Sprintf("action %s on %s skipped: policy %s reached its limit of %d actions per hour", c.action, c.name, pol.Metadata.Name, pol.Spec.MaxActionsPerHour),
						Kind:    v1.KindAutomationPolicy, Name: pol.Metadata.Name})
				}
				continue
			}
		}

		nowMs := now.UnixMilli()
		actionName := fmt.Sprintf("act-%s-%d", actionHash(c.action, c.kind, c.ns, c.name), nowMs)
		act := &v1.AutomationAction{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAutomationAction},
			Metadata: v1.ObjectMeta{
				Name: actionName, Namespace: v1.DefaultNamespace,
				Labels: map[string]string{"action": c.action, "targetKind": c.kind, "target": c.name, "policy": pol.Metadata.Name},
			},
			Spec: v1.AutomationActionSpec{
				Policy: pol.Metadata.Name, Action: c.action, Mode: mode,
				TargetKind: c.kind, TargetNamespace: c.ns, TargetName: c.name, Trigger: c.trigger,
				Observed: c.rec.Observed, Decision: c.rec.Decision, Rationale: c.rec.Rationale, Evidence: c.rec.Evidence,
				Confidence: c.rec.Confidence, Uncertainty: c.rec.Uncertainty, ExpectedOutcome: c.rec.ExpectedOutcome,
				Parameters: c.params,
			},
			Status: v1.AutomationActionStatus{State: state},
		}

		if mode == "observe" {
			if err := storage.AutomationActions.Create(ctx, e.store, act); err != nil {
				if errors.Is(err, storage.ErrAlreadyExists) {
					continue
				}
				return err
			}
			lastAny[key] = now
			e.emitActionEvent(ctx, act)
			e.countAction(c.action, state)
			processed++
			continue
		}

		if mode == "approval" {
			ttl := pol.Spec.ApprovalTTLMinutes
			if ttl <= 0 {
				ttl = 60
			}
			expires := now.Add(time.Duration(ttl) * time.Minute)
			approvalName := fmt.Sprintf("apr-%s-%d", actionHash(c.action, c.kind, c.ns, c.name), nowMs)
			ap := &v1.Approval{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindApproval},
				Metadata: v1.ObjectMeta{
					Name: approvalName, Namespace: v1.DefaultNamespace,
					Labels:      map[string]string{"action": c.action, "targetKind": c.kind, "target": c.name, "state": v1.ApprovalPending},
					Annotations: map[string]string{"bowline.io/action": v1.DefaultNamespace + "/" + actionName, "bowline.io/policy": pol.Metadata.Name},
				},
				Spec: v1.ApprovalSpec{
					Action: c.action, TargetKind: c.kind, TargetNamespace: c.ns, TargetName: c.name,
					RequestedBy: "automation:" + pol.Metadata.Name, Trigger: c.trigger,
					Observed: c.rec.Observed, Decision: c.rec.Decision, Rationale: c.rec.Rationale, Evidence: c.rec.Evidence,
					Confidence: c.rec.Confidence, Uncertainty: c.rec.Uncertainty, ExpectedOutcome: c.rec.ExpectedOutcome,
					Parameters: c.params, ExpiresAt: &expires,
				},
				Status: v1.ApprovalStatus{State: v1.ApprovalPending},
			}
			act.Status.Approval = v1.DefaultNamespace + "/" + approvalName
			act.Status.State = "pending-approval"
			if err := storage.AutomationActions.Create(ctx, e.store, act); err != nil {
				if errors.Is(err, storage.ErrAlreadyExists) {
					continue
				}
				return err
			}
			if err := storage.Approvals.Create(ctx, e.store, ap); err != nil {
				if errors.Is(err, storage.ErrAlreadyExists) {
					continue
				}
				return err
			}
			lastAny[key] = now
			e.emitActionEvent(ctx, act)
			if e.bus != nil {
				e.bus.Emit(ctx, &v1.Event{
					Type: v1.EventWarning, Reason: "ApprovalRequested", Severity: v1.SeverityWarning, Source: "automation", Actor: "automation:" + pol.Metadata.Name,
					Message: fmt.Sprintf("approval requested for %s on %s: %s", c.action, c.name, c.rec.Decision),
					Kind:    v1.KindApproval, Namespace: ap.Metadata.Namespace, Name: ap.Metadata.Name,
					Labels: map[string]string{"action": c.action, "target": c.name},
				})
			}
			e.countAction(c.action, "pending-approval")
			processed++
			continue
		}

		// Automatic execution.
		result, execErr := e.execute(ctx, c.action, c.ns, c.name, c.params, "automation:"+pol.Metadata.Name)
		execTime := e.now()
		act.Status.ExecutedAt = &execTime
		if execErr != nil {
			act.Status.State = "failed"
			act.Status.Error = execErr.Error()
		} else {
			act.Status.State = "executed"
			act.Status.Result = result
		}
		if err := storage.AutomationActions.Create(ctx, e.store, act); err != nil {
			if errors.Is(err, storage.ErrAlreadyExists) {
				continue
			}
			return err
		}
		lastAny[key] = now
		if execErr != nil {
			lastFailed[key] = now
		} else {
			executedLastHour++
			lastActionAt[pol.Metadata.Name] = now
		}
		e.emitActionEvent(ctx, act)
		e.countAction(c.action, act.Status.State)
		processed++
	}
	_ = processed
	_ = lastActionAt
	return e.updatePolicyStatus(ctx, enabled, now, executedLastHour, pendingApprovals, inMaintAny)
}

func (e *Engine) countAction(action, state string) {
	if e.metrics != nil {
		e.metrics.AutomationActions.WithLabelValues(action, state).Inc()
	}
}

func (e *Engine) emitActionEvent(ctx context.Context, act *v1.AutomationAction) {
	if e.bus == nil {
		return
	}
	typ := v1.EventNormal
	sev := v1.SeverityInfo
	if act.Status.State == "failed" {
		typ = v1.EventWarning
		sev = v1.SeverityWarning
	}
	msg := fmt.Sprintf("%s %s on %s: %s", act.Spec.Mode, act.Spec.Action, act.Spec.TargetName, act.Spec.Decision)
	if act.Status.Result != "" {
		msg += " (" + act.Status.Result + ")"
	}
	if act.Status.Error != "" {
		msg += " — error: " + act.Status.Error
	}
	e.bus.Emit(ctx, &v1.Event{
		Type: typ, Reason: "AutomationAction", Severity: sev, Source: "automation", Actor: "automation:" + act.Spec.Policy,
		Message: msg, Kind: v1.KindAutomationAction, Namespace: act.Metadata.Namespace, Name: act.Metadata.Name,
		Labels: map[string]string{"action": act.Spec.Action, "targetKind": act.Spec.TargetKind, "target": act.Spec.TargetName, "state": act.Status.State},
	})
}

func (e *Engine) updatePolicyStatus(ctx context.Context, enabled []*v1.AutomationPolicy, now time.Time, lastHour, pending int, inMaint bool) error {
	for _, p := range enabled {
		st := p.Status
		st.ActionsLastHour = lastHour
		ev := now
		st.LastEvaluatedAt = &ev
		st.InMaintenance = inMaintenance(&p.Spec, now)
		if st == p.Status {
			continue
		}
		p.Status = st
		if err := storage.AutomationPolicies.Update(ctx, e.store, p); err != nil && !errors.Is(err, storage.ErrConflict) {
			return err
		}
	}
	return nil
}

// execute performs an action. It is idempotent enough to be retried: cordoning
// a cordoned node or rescheduling a pending allocation is a no-op.
func (e *Engine) execute(ctx context.Context, action, ns, name string, params map[string]any, actor string) (string, error) {
	switch action {
	case v1.ActionRescheduleAllocation:
		targetNS := ns
		if targetNS == "" {
			targetNS = v1.DefaultNamespace
		}
		a, err := storage.Allocations.Get(ctx, e.store, targetNS, name)
		if err != nil {
			return "", err
		}
		if a.Status.Phase != v1.AllocFailed && a.Status.Phase != v1.AllocLost {
			return "", fmt.Errorf("allocation %s is %s, only Failed or Lost allocations can be rescheduled", name, a.Status.Phase)
		}
		a.Spec.Node = ""
		a.Spec.ScheduledAt = nil
		a.Spec.RestartCount++
		a.Status.Phase = v1.AllocPending
		a.Status.Message = "rescheduled by automation: " + actor
		a.Status.PID = 0
		a.Status.ContainerID = ""
		a.Status.StartedAt = nil
		a.Status.FinishedAt = nil
		a.Status.ExitCode = nil
		a.Status.Health = ""
		a.Status.FailureReason = ""
		a.Status.Attempt = a.Spec.RestartCount
		if err := storage.Allocations.Update(ctx, e.store, a); err != nil {
			return "", err
		}
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "AllocationRescheduled", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("allocation %s returned to the scheduling queue by %s", name, actor), Kind: v1.KindAllocation, Namespace: targetNS, Name: name})
		return "allocation returned to the scheduling queue", nil

	case v1.ActionCordonNode:
		n, err := storage.Nodes.Get(ctx, e.store, "", name)
		if err != nil {
			return "", err
		}
		if n.Spec.Unschedulable {
			return "node was already cordoned", nil
		}
		n.Spec.Unschedulable = true
		n.Spec.CordonReason = "cordoned by automation (" + actor + ")"
		if err := storage.Nodes.Update(ctx, e.store, n); err != nil {
			return "", err
		}
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "NodeCordoned", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("node %s cordoned by %s", name, actor), Kind: v1.KindNode, Name: name})
		return "node cordoned", nil

	case v1.ActionDrainNode:
		n, err := storage.Nodes.Get(ctx, e.store, "", name)
		if err != nil {
			return "", err
		}
		if !n.Spec.Unschedulable {
			n.Spec.Unschedulable = true
			n.Spec.CordonReason = "drained by automation (" + actor + ")"
			if err := storage.Nodes.Update(ctx, e.store, n); err != nil {
				return "", err
			}
		}
		allocs, err := storage.Allocations.List(ctx, e.store, "")
		if err != nil {
			return "", err
		}
		evicted := 0
		for _, a := range allocs {
			if a.Spec.Node != name || !a.Active() {
				continue
			}
			a.Spec.Node = ""
			a.Spec.ScheduledAt = nil
			a.Status.Phase = v1.AllocPending
			a.Status.Message = "evicted by node drain (" + actor + ")"
			a.Status.PID = 0
			a.Status.ContainerID = ""
			a.Status.StartedAt = nil
			if err := storage.Allocations.Update(ctx, e.store, a); err != nil {
				if errors.Is(err, storage.ErrConflict) {
					return "", fmt.Errorf("conflict while evicting allocation %s; retry", a.Metadata.Name)
				}
				return "", err
			}
			evicted++
			e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "AllocationEvicted", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
				Message: fmt.Sprintf("allocation %s evicted from drained node %s", a.Metadata.Name, name), Kind: v1.KindAllocation, Namespace: a.Metadata.Namespace, Name: a.Metadata.Name})
		}
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "NodeDrained", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("node %s drained by %s (%d allocations rescheduled)", name, actor, evicted), Kind: v1.KindNode, Name: name})
		return fmt.Sprintf("node cordoned and %d allocation(s) rescheduled", evicted), nil

	case v1.ActionRestartWorkload:
		targetNS := ns
		if targetNS == "" {
			targetNS = v1.DefaultNamespace
		}
		allocs, err := storage.Allocations.List(ctx, e.store, targetNS)
		if err != nil {
			return "", err
		}
		restarted := 0
		for _, a := range allocs {
			if a.Spec.Workload != name {
				continue
			}
			if !a.Active() && a.Status.Phase != v1.AllocFailed && a.Status.Phase != v1.AllocLost {
				continue
			}
			a.Spec.Node = ""
			a.Spec.ScheduledAt = nil
			a.Spec.RestartCount++
			a.Status.Phase = v1.AllocPending
			a.Status.Message = "restarted by automation (" + actor + ")"
			a.Status.PID = 0
			a.Status.ContainerID = ""
			a.Status.StartedAt = nil
			a.Status.FinishedAt = nil
			a.Status.ExitCode = nil
			a.Status.Health = ""
			a.Status.FailureReason = ""
			a.Status.Attempt = a.Spec.RestartCount
			if err := storage.Allocations.Update(ctx, e.store, a); err != nil {
				if errors.Is(err, storage.ErrConflict) {
					return "", fmt.Errorf("conflict while restarting allocation %s; retry", a.Metadata.Name)
				}
				return "", err
			}
			restarted++
		}
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadRestarted", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("workload %s/%s restarted by %s (%d allocations)", targetNS, name, actor, restarted), Kind: v1.KindWorkload, Namespace: targetNS, Name: name})
		return fmt.Sprintf("%d allocation(s) returned to the scheduling queue", restarted), nil

	case v1.ActionScaleWorkload:
		targetNS := ns
		if targetNS == "" {
			targetNS = v1.DefaultNamespace
		}
		replicasF, ok := params["replicas"].(float64)
		if !ok {
			if ri, ok2 := params["replicas"].(int); ok2 {
				replicasF = float64(ri)
				ok = true
			}
		}
		if !ok || replicasF < 0 || replicasF > 1000 {
			return "", errors.New("scale-workload requires a replicas parameter between 0 and 1000")
		}
		w, err := storage.Workloads.Get(ctx, e.store, targetNS, name)
		if err != nil {
			return "", err
		}
		old := w.Spec.Replicas
		w.Spec.Replicas = int32(replicasF)
		if err := storage.Workloads.Update(ctx, e.store, w); err != nil {
			return "", err
		}
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadScaled", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("workload %s/%s scaled from %d to %d by %s", targetNS, name, old, w.Spec.Replicas, actor), Kind: v1.KindWorkload, Namespace: targetNS, Name: name})
		return fmt.Sprintf("workload scaled from %d to %d replicas", old, w.Spec.Replicas), nil
	}
	return "", fmt.Errorf("unknown automation action %q", action)
}

// Approve approves a pending approval and executes its action.
func (e *Engine) Approve(ctx context.Context, approvalNS, name, actor, reason string) (*v1.Approval, error) {
	ap, err := storage.Approvals.Get(ctx, e.store, approvalNS, name)
	if err != nil {
		return nil, err
	}
	now := e.now()
	if ap.Status.State != v1.ApprovalPending {
		return nil, fmt.Errorf("approval %s is already %s", name, ap.Status.State)
	}
	if ap.Spec.ExpiresAt != nil && now.After(*ap.Spec.ExpiresAt) {
		ap.Status.State = v1.ApprovalExpired
		ap.Status.Result = "expired before approval"
		if uerr := storage.Approvals.Update(ctx, e.store, ap); uerr != nil && !errors.Is(uerr, storage.ErrConflict) {
			return nil, uerr
		}
		return ap, fmt.Errorf("approval %s has expired", name)
	}
	ap.Status.State = v1.ApprovalApproved
	ap.Status.DecidedBy = actor
	ap.Status.DecidedAt = &now
	ap.Status.DecisionReason = reason
	if err := storage.Approvals.Update(ctx, e.store, ap); err != nil {
		return nil, err
	}
	// Execute the linked action.
	actNS, actName := v1.DefaultNamespace, ""
	if v := ap.Metadata.Annotations["bowline.io/action"]; v != "" {
		if ns, n, ok := strings.Cut(v, "/"); ok {
			actNS, actName = ns, n
		}
	}
	if actName == "" {
		ap.Status.State = v1.ApprovalFailed
		ap.Status.Result = "approval has no linked action"
		_ = storage.Approvals.Update(ctx, e.store, ap)
		return ap, errors.New("approval has no linked action")
	}
	act, err := storage.AutomationActions.Get(ctx, e.store, actNS, actName)
	if err != nil {
		ap.Status.State = v1.ApprovalFailed
		ap.Status.Result = "linked action not found: " + err.Error()
		_ = storage.Approvals.Update(ctx, e.store, ap)
		return ap, err
	}
	if act.Status.State != "pending-approval" {
		return ap, fmt.Errorf("linked action %s is %s, not pending-approval", actName, act.Status.State)
	}
	result, execErr := e.execute(ctx, act.Spec.Action, act.Spec.TargetNamespace, act.Spec.TargetName, act.Spec.Parameters, "approval:"+actor)
	execAt := e.now()
	act.Status.ExecutedAt = &execAt
	if execErr != nil {
		act.Status.State = "failed"
		act.Status.Error = execErr.Error()
		ap.Status.State = v1.ApprovalFailed
		ap.Status.Result = "action failed: " + execErr.Error()
	} else {
		act.Status.State = "executed"
		act.Status.Result = result
		ap.Status.State = v1.ApprovalExecuted
		ap.Status.ExecutedAt = &execAt
		ap.Status.Result = result
	}
	if uerr := storage.AutomationActions.Update(ctx, e.store, act); uerr != nil && !errors.Is(uerr, storage.ErrConflict) {
		e.log.Warn("failed to update automation action after approval", "action", actName, "error", uerr)
	}
	if uerr := storage.Approvals.Update(ctx, e.store, ap); uerr != nil && !errors.Is(uerr, storage.ErrConflict) {
		return ap, uerr
	}
	if e.bus != nil {
		typ := v1.EventNormal
		if execErr != nil {
			typ = v1.EventWarning
		}
		e.bus.Emit(ctx, &v1.Event{Type: typ, Reason: "ApprovalDecided", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("approval %s approved by %s: %s", name, actor, ap.Status.Result), Kind: v1.KindApproval, Namespace: approvalNS, Name: name,
			Labels: map[string]string{"action": act.Spec.Action, "target": act.Spec.TargetName}})
	}
	if execErr != nil {
		return ap, fmt.Errorf("action %s failed: %w", act.Spec.Action, execErr)
	}
	return ap, nil
}

// Reject rejects a pending approval.
func (e *Engine) Reject(ctx context.Context, approvalNS, name, actor, reason string) (*v1.Approval, error) {
	ap, err := storage.Approvals.Get(ctx, e.store, approvalNS, name)
	if err != nil {
		return nil, err
	}
	now := e.now()
	if ap.Status.State != v1.ApprovalPending {
		return nil, fmt.Errorf("approval %s is already %s", name, ap.Status.State)
	}
	ap.Status.State = v1.ApprovalRejected
	ap.Status.DecidedBy = actor
	ap.Status.DecidedAt = &now
	ap.Status.DecisionReason = reason
	var conflict error
	if err := storage.Approvals.Update(ctx, e.store, ap); err != nil {
		return nil, err
	}
	if v := ap.Metadata.Annotations["bowline.io/action"]; v != "" {
		if ns, n, ok := strings.Cut(v, "/"); ok {
			if act, aerr := storage.AutomationActions.Get(ctx, e.store, ns, n); aerr == nil && act.Status.State == "pending-approval" {
				act.Status.State = "rejected"
				act.Status.Result = "rejected by " + actor + ": " + reason
				if uerr := storage.AutomationActions.Update(ctx, e.store, act); uerr != nil {
					conflict = uerr
				}
			} else if aerr != nil && !errors.Is(aerr, storage.ErrNotFound) {
				conflict = aerr
			}
		}
	}
	if e.bus != nil {
		e.bus.Emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "ApprovalRejected", Severity: v1.SeverityInfo, Source: "automation", Actor: actor,
			Message: fmt.Sprintf("approval %s rejected by %s: %s", name, actor, reason), Kind: v1.KindApproval, Namespace: approvalNS, Name: name,
			Labels: map[string]string{"action": ap.Spec.Action, "target": ap.Spec.TargetName}})
	}
	if conflict != nil {
		return ap, fmt.Errorf("approval saved but linked action update failed: %w", conflict)
	}
	return ap, nil
}
