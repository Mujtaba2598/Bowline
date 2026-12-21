// Package validation contains the resource validation and defaulting rules
// that the API server, the CLI and the SDK share.
package validation

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// FieldError describes one invalid field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is a collection of field errors.
type Error struct {
	Fields []FieldError `json:"fields"`
}

func (e *Error) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		parts = append(parts, f.Field+": "+f.Message)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// NewError builds a validation error from field errors.
func NewError(fields ...FieldError) *Error {
	return &Error{Fields: fields}
}

var (
	dnsLabelRe    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	labelKeyRe    = regexp.MustCompile(`^([a-z0-9]([-a-z0-9.]*[a-z0-9])?/)?[A-Za-z0-9]([-A-Za-z0-9_.]*[A-Za-z0-9])?$`)
	envKeyRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	validRuntimes = map[string]bool{v1.RuntimeProcess: true, v1.RuntimeDocker: true}
)

// MaxNameLength is the maximum length of a resource name.
const MaxNameLength = 63

// ValidateName checks a DNS-1123 label used for resource names and node names.
func ValidateName(field, name string) *FieldError {
	if name == "" {
		return &FieldError{Field: field, Message: "is required"}
	}
	if len(name) > MaxNameLength {
		return &FieldError{Field: field, Message: fmt.Sprintf("must be at most %d characters", MaxNameLength)}
	}
	if !dnsLabelRe.MatchString(name) {
		return &FieldError{Field: field, Message: "must contain only lowercase letters, digits and '-', and must start and end with a letter or digit"}
	}
	return nil
}

// ValidateLabels checks label keys and values.
func ValidateLabels(field string, labels map[string]string) []FieldError {
	var errs []FieldError
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := labels[k]
		if len(k) == 0 || len(k) > 253 || !labelKeyRe.MatchString(k) {
			errs = append(errs, FieldError{Field: field + "." + k, Message: "invalid label key"})
		}
		if len(v) > 63 {
			errs = append(errs, FieldError{Field: field + "." + k, Message: "label value must be at most 63 characters"})
		}
	}
	return errs
}

func isPositiveOrZero(n int64) bool { return n >= 0 }

// DefaultWorkload fills in default values on a workload spec.
func DefaultWorkload(w *v1.Workload) {
	if w.APIVersion == "" {
		w.APIVersion = v1.APIVersion
	}
	w.Kind = v1.KindWorkload
	if w.Metadata.Namespace == "" {
		w.Metadata.Namespace = v1.DefaultNamespace
	}
	s := &w.Spec
	if s.Cluster == "" {
		s.Cluster = v1.DefaultCluster
	}
	if s.Runtime == "" {
		if s.Image != "" {
			s.Runtime = v1.RuntimeDocker
		} else {
			s.Runtime = v1.RuntimeProcess
		}
	}
	if s.RestartPolicy == "" {
		s.RestartPolicy = v1.RestartAlways
	}
	if s.SchedulingStrategy == "" {
		s.SchedulingStrategy = v1.StrategyBalanced
	}
	if s.Resources.Requests.CPU == 0 {
		s.Resources.Requests.CPU = 100
	}
	if s.Resources.Requests.Memory == 0 {
		s.Resources.Requests.Memory = 64 * 1024 * 1024
	}
	if s.Resources.Limits.CPU < 0 || s.Resources.Limits.Memory < 0 {
		s.Resources.Limits = v1.ResourceList{}
	}
	if s.Resources.Limits.CPU != 0 && s.Resources.Limits.CPU < s.Resources.Requests.CPU {
		s.Resources.Limits.CPU = s.Resources.Requests.CPU
	}
	if s.Resources.Limits.Memory != 0 && s.Resources.Limits.Memory < s.Resources.Requests.Memory {
		s.Resources.Limits.Memory = s.Resources.Requests.Memory
	}
	if s.Priority < 0 {
		s.Priority = 0
	}
	if s.Priority > 1000 {
		s.Priority = 1000
	}
	if s.HealthCheck != nil {
		if s.HealthCheck.Type == "" {
			s.HealthCheck.Type = "process"
		}
		if s.HealthCheck.IntervalSeconds <= 0 {
			s.HealthCheck.IntervalSeconds = 10
		}
		if s.HealthCheck.TimeoutSeconds <= 0 {
			s.HealthCheck.TimeoutSeconds = 3
		}
		if s.HealthCheck.FailureThreshold <= 0 {
			s.HealthCheck.FailureThreshold = 3
		}
	}
}

// ValidateWorkload validates a workload after defaulting.
func ValidateWorkload(w *v1.Workload) []FieldError {
	var errs []FieldError
	if e := ValidateName("metadata.name", w.Metadata.Name); e != nil {
		errs = append(errs, *e)
	}
	if w.Metadata.Namespace == "" {
		errs = append(errs, FieldError{Field: "metadata.namespace", Message: "is required"})
	} else if e := ValidateName("metadata.namespace", w.Metadata.Namespace); e != nil {
		errs = append(errs, *e)
	}
	errs = append(errs, ValidateLabels("metadata.labels", w.Metadata.Labels)...)

	s := w.Spec
	if !validRuntimes[s.Runtime] {
		errs = append(errs, FieldError{Field: "spec.runtime", Message: "must be one of: process, docker"})
	}
	if s.Runtime == v1.RuntimeDocker && strings.TrimSpace(s.Image) == "" {
		errs = append(errs, FieldError{Field: "spec.image", Message: "is required for the docker runtime"})
	}
	if s.Runtime == v1.RuntimeProcess && len(s.Command) == 0 {
		errs = append(errs, FieldError{Field: "spec.command", Message: "is required for the process runtime"})
	}
	if s.Runtime == v1.RuntimeProcess && s.Image != "" {
		errs = append(errs, FieldError{Field: "spec.image", Message: "is not valid for the process runtime"})
	}
	if s.Replicas < 0 {
		errs = append(errs, FieldError{Field: "spec.replicas", Message: "must be 0 or greater"})
	}
	if s.Replicas > 1000 {
		errs = append(errs, FieldError{Field: "spec.replicas", Message: "must be at most 1000"})
	}
	if s.Runtime == v1.RuntimeDocker && s.Replicas > 1 {
		// Replicas are separate allocations, each with its own container.
		// This is allowed; no error here.
		_ = s.Replicas
	}
	if s.RestartPolicy != v1.RestartAlways && s.RestartPolicy != v1.RestartOnFailure && s.RestartPolicy != v1.RestartNever {
		errs = append(errs, FieldError{Field: "spec.restartPolicy", Message: "must be one of: Always, OnFailure, Never"})
	}
	if s.SchedulingStrategy != v1.StrategyBalanced && s.SchedulingStrategy != v1.StrategyBinpack {
		errs = append(errs, FieldError{Field: "spec.schedulingStrategy", Message: "must be one of: balanced, binpack"})
	}
	if s.Priority < 0 || s.Priority > 1000 {
		errs = append(errs, FieldError{Field: "spec.priority", Message: "must be between 0 and 1000"})
	}
	req := s.Resources.Requests
	if !isPositiveOrZero(req.CPU) || !isPositiveOrZero(req.Memory) || !isPositiveOrZero(req.GPU) {
		errs = append(errs, FieldError{Field: "spec.resources.requests", Message: "must not be negative"})
	}
	if req.CPU > 100000 {
		errs = append(errs, FieldError{Field: "spec.resources.requests.cpuMilli", Message: "must be at most 100000 (100 CPUs)"})
	}
	if req.Memory > 1<<50 {
		errs = append(errs, FieldError{Field: "spec.resources.requests.memoryBytes", Message: "is too large"})
	}
	if req.GPU > 64 {
		errs = append(errs, FieldError{Field: "spec.resources.requests.gpu", Message: "must be at most 64"})
	}
	lim := s.Resources.Limits
	if !isPositiveOrZero(lim.CPU) || !isPositiveOrZero(lim.Memory) || !isPositiveOrZero(lim.GPU) {
		errs = append(errs, FieldError{Field: "spec.resources.limits", Message: "must not be negative"})
	}
	if lim.CPU != 0 && lim.CPU < req.CPU {
		errs = append(errs, FieldError{Field: "spec.resources.limits.cpuMilli", Message: "must be 0 or at least the request"})
	}
	if lim.Memory != 0 && lim.Memory < req.Memory {
		errs = append(errs, FieldError{Field: "spec.resources.limits.memoryBytes", Message: "must be 0 or at least the request"})
	}
	errs = append(errs, ValidateLabels("spec.nodeSelector", s.NodeSelector)...)
	envKeys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		envKeys = append(envKeys, k)
	}
	sort.Strings(envKeys)
	for _, k := range envKeys {
		if !envKeyRe.MatchString(k) {
			errs = append(errs, FieldError{Field: "spec.env." + k, Message: "invalid environment variable name"})
		}
		if strings.ContainsRune(s.Env[k], 0) {
			errs = append(errs, FieldError{Field: "spec.env." + k, Message: "must not contain NUL"})
		}
	}
	secretEnvKeys := make([]string, 0, len(s.SecretEnv))
	for k := range s.SecretEnv {
		secretEnvKeys = append(secretEnvKeys, k)
	}
	sort.Strings(secretEnvKeys)
	for _, k := range secretEnvKeys {
		if !envKeyRe.MatchString(k) {
			errs = append(errs, FieldError{Field: "spec.secretEnv." + k, Message: "invalid environment variable name"})
		}
		ref := s.SecretEnv[k]
		if fe := ValidateName("spec.secretEnv."+k+".secret", ref.Secret); fe != nil {
			errs = append(errs, *fe)
		}
		if ref.Key == "" {
			errs = append(errs, FieldError{Field: "spec.secretEnv." + k + ".key", Message: "is required"})
		}
		if ref.Namespace != "" {
			if fe := ValidateName("spec.secretEnv."+k+".namespace", ref.Namespace); fe != nil {
				errs = append(errs, *fe)
			}
		}
	}
	if s.Affinity != nil {
		if s.Affinity.NodeAffinity != nil {
			errs = append(errs, ValidateLabels("spec.affinity.nodeAffinity.required", s.Affinity.NodeAffinity.Required)...)
			for i, term := range s.Affinity.NodeAffinity.Preferred {
				if term.Weight < 0 || term.Weight > 100 {
					errs = append(errs, FieldError{Field: fmt.Sprintf("spec.affinity.nodeAffinity.preferred[%d].weight", i), Message: "must be between 0 and 100"})
				}
				if len(term.MatchLabels) == 0 {
					errs = append(errs, FieldError{Field: fmt.Sprintf("spec.affinity.nodeAffinity.preferred[%d].matchLabels", i), Message: "must not be empty"})
				}
				errs = append(errs, ValidateLabels(fmt.Sprintf("spec.affinity.nodeAffinity.preferred[%d].matchLabels", i), term.MatchLabels)...)
			}
		}
		if s.Affinity.AntiAffinity != nil {
			aa := s.Affinity.AntiAffinity
			if aa.TopologyKey != "" && strings.ContainsAny(aa.TopologyKey, " /") {
				errs = append(errs, FieldError{Field: "spec.affinity.antiAffinity.topologyKey", Message: "must be a plain label key without spaces or '/'"})
			}
		}
	}
	if s.HealthCheck != nil {
		hc := s.HealthCheck
		switch hc.Type {
		case "process":
		case "http":
			if hc.Port <= 0 || hc.Port > 65535 {
				errs = append(errs, FieldError{Field: "spec.healthCheck.port", Message: "must be between 1 and 65535 for http health checks"})
			}
			if hc.HTTPPath != "" && !strings.HasPrefix(hc.HTTPPath, "/") {
				errs = append(errs, FieldError{Field: "spec.healthCheck.httpPath", Message: "must start with '/'"})
			}
			if hc.IntervalSeconds < 1 || hc.TimeoutSeconds < 1 || hc.FailureThreshold < 1 {
				errs = append(errs, FieldError{Field: "spec.healthCheck", Message: "intervalSeconds, timeoutSeconds and failureThreshold must be at least 1"})
			}
		default:
			errs = append(errs, FieldError{Field: "spec.healthCheck.type", Message: "must be one of: process, http"})
		}
	}
	return errs
}

// ValidatePolicy validates an automation policy.
func ValidatePolicy(p *v1.AutomationPolicySpec) []FieldError {
	var errs []FieldError
	if p.Mode != v1.PolicyModeEnforce && p.Mode != v1.PolicyModeObserve {
		errs = append(errs, FieldError{Field: "spec.mode", Message: "must be one of: enforce, observe"})
	}
	known := map[string]bool{
		v1.ActionRescheduleAllocation: true, v1.ActionCordonNode: true, v1.ActionDrainNode: true,
		v1.ActionRestartWorkload: true, v1.ActionScaleWorkload: true,
	}
	for i, a := range p.AllowedActions {
		if !known[a] {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.allowedActions[%d]", i), Message: "unknown action " + a})
		}
	}
	for i, a := range p.RequireApprovalFor {
		if !known[a] {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.requireApprovalFor[%d]", i), Message: "unknown action " + a})
		}
	}
	if p.MaxActionsPerHour < 0 {
		errs = append(errs, FieldError{Field: "spec.maxActionsPerHour", Message: "must be 0 (unlimited) or greater"})
	}
	for i, w := range p.MaintenanceWindows {
		if !validClock(w.StartUTC) {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.maintenanceWindows[%d].startUtc", i), Message: "must be HH:MM"})
		}
		if !validClock(w.EndUTC) {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.maintenanceWindows[%d].endUtc", i), Message: "must be HH:MM"})
		}
		for _, d := range w.Days {
			if !validDay(d) {
				errs = append(errs, FieldError{Field: fmt.Sprintf("spec.maintenanceWindows[%d].days", i), Message: "must contain Mon, Tue, Wed, Thu, Fri, Sat or Sun"})
				break
			}
		}
	}
	if p.FailureThreshold < 0 || p.NodeFailureThreshold < 0 || p.ApprovalTTLMinutes < 0 {
		errs = append(errs, FieldError{Field: "spec", Message: "thresholds must not be negative"})
	}
	return errs
}

func validClock(s string) bool {
	var h, m int
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil {
		return false
	}
	return len(s) == 5 && h >= 0 && h < 24 && m >= 0 && m < 60
}

func validDay(d string) bool {
	switch d {
	case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
		return true
	}
	return false
}

// ValidateRole validates a role spec.
func ValidateRole(r *v1.RoleSpec) []FieldError {
	var errs []FieldError
	if len(r.Rules) == 0 {
		errs = append(errs, FieldError{Field: "spec.rules", Message: "must have at least one rule"})
	}
	for i, rule := range r.Rules {
		if len(rule.Resources) == 0 {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.rules[%d].resources", i), Message: "must not be empty"})
		}
		if len(rule.Verbs) == 0 {
			errs = append(errs, FieldError{Field: fmt.Sprintf("spec.rules[%d].verbs", i), Message: "must not be empty"})
		}
		for _, verb := range rule.Verbs {
			switch verb {
			case "*", "get", "list", "watch", "create", "update", "patch", "delete":
			default:
				errs = append(errs, FieldError{Field: fmt.Sprintf("spec.rules[%d].verbs", i), Message: "unknown verb " + verb})
			}
		}
	}
	return errs
}
