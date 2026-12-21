// Package securitysdk composes Phase 7 security helpers.
package securitysdk

import (
	"github.com/Mujtaba2598/Bowline/pkg/rbac"
	"github.com/Mujtaba2598/Bowline/pkg/secureconfig"
	"github.com/Mujtaba2598/Bowline/pkg/securityaudit"
	"github.com/Mujtaba2598/Bowline/pkg/securitypolicy"
)

// SDK composes security components.
type SDK struct {
	RBAC   *rbac.Engine
	Policy securitypolicy.Policy
	Audit  *securityaudit.InMemoryWriter
	Config secureconfig.Validator
}

// New creates an SDK.
func New() *SDK {
	return &SDK{
		RBAC:   rbac.NewEngine(),
		Audit:  securityaudit.NewInMemoryWriter(),
		Config: secureconfig.Validator{},
	}
}

// Authorize delegates to RBAC.
func (s *SDK) Authorize(subject, resource, action, scope string) rbac.Decision {
	return s.RBAC.Authorize(subject, resource, action, scope)
}

// EvaluatePolicy delegates to securitypolicy.
func (s *SDK) EvaluatePolicy(p securitypolicy.Policy, runtime string, cpu, mem int64, priv bool) securitypolicy.Decision {
	return securitypolicy.Evaluate(p, runtime, cpu, mem, priv)
}
