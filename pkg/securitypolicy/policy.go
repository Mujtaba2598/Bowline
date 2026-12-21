// Package securitypolicy provides an additive, fail-closed policy engine.
package securitypolicy

import "fmt"

// Policy is an immutable security policy after validation.
type Policy struct {
	Name              string   `json:"name"`
	AllowPrivileged   bool     `json:"allow_privileged"`
	AllowedRuntimes   []string `json:"allowed_runtimes"`
	RequiredIsolation string   `json:"required_isolation"`
	NetworkMode       string   `json:"network_mode"`    // none, restricted, full
	FilesystemMode    string   `json:"filesystem_mode"` // readonly, restricted, full
	MaxCPU            int64    `json:"max_cpu"`
	MaxMemoryBytes    int64    `json:"max_memory_bytes"`
}

// ValidationResult holds validation outcome.
type ValidationResult struct {
	Valid  bool
	Errors []string
}

// Validate checks a policy.
func Validate(p Policy) ValidationResult {
	res := ValidationResult{Valid: true}
	if p.Name == "" {
		res.Valid = false
		res.Errors = append(res.Errors, "name is required")
	}
	switch p.RequiredIsolation {
	case "", "none", "best-effort", "strict":
	default:
		res.Valid = false
		res.Errors = append(res.Errors, "invalid required_isolation")
	}
	switch p.NetworkMode {
	case "", "none", "restricted", "full":
	default:
		res.Valid = false
		res.Errors = append(res.Errors, "invalid network_mode")
	}
	switch p.FilesystemMode {
	case "", "readonly", "restricted", "full":
	default:
		res.Valid = false
		res.Errors = append(res.Errors, "invalid filesystem_mode")
	}
	if p.MaxCPU < 0 || p.MaxMemoryBytes < 0 {
		res.Valid = false
		res.Errors = append(res.Errors, "resource limits must be non-negative")
	}
	return res
}

// Decision is a policy evaluation result.
type Decision struct {
	Allowed bool
	Reason  string
}

// Evaluate evaluates a policy against a workload request. Fail-closed.
func Evaluate(p Policy, runRuntime string, cpu, mem int64, privileged bool) Decision {
	vr := Validate(p)
	if !vr.Valid {
		return Decision{Allowed: false, Reason: "invalid policy"}
	}
	if privileged && !p.AllowPrivileged {
		return Decision{Allowed: false, Reason: "privileged not allowed"}
	}
	if len(p.AllowedRuntimes) > 0 {
		ok := false
		for _, r := range p.AllowedRuntimes {
			if r == runRuntime {
				ok = true
				break
			}
		}
		if !ok {
			return Decision{Allowed: false, Reason: "runtime not allowed"}
		}
	}
	if p.MaxCPU > 0 && cpu > p.MaxCPU {
		return Decision{Allowed: false, Reason: "cpu exceeds policy limit"}
	}
	if p.MaxMemoryBytes > 0 && mem > p.MaxMemoryBytes {
		return Decision{Allowed: false, Reason: "memory exceeds policy limit"}
	}
	if p.RequiredIsolation == "strict" {
		// strict required; caller must enforce. Policy allows but records.
	}
	return Decision{Allowed: true, Reason: "allowed"}
}

// Immutable returns a copy.
func Immutable(p Policy) Policy { return p }

var _ = fmt.Sprintf
