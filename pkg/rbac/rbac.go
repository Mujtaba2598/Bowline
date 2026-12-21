// Package rbac provides an additive role-based access control engine.
package rbac

import (
	"fmt"
	"sync"
)

// Permission is an action on a resource type.
type Permission struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

// Role is a set of permissions.
type Role struct {
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

// Binding binds a subject to a role in a scope.
type Binding struct {
	Subject string `json:"subject"`
	Role    string `json:"role"`
	Scope   string `json:"scope"` // namespace or "*"
}

// Engine evaluates authorization.
type Engine struct {
	mu       sync.RWMutex
	roles    map[string]Role
	bindings []Binding
}

// NewEngine creates an engine with built-in roles.
func NewEngine() *Engine {
	e := &Engine{roles: map[string]Role{}, bindings: []Binding{}}
	e.roles["admin"] = Role{Name: "admin", Permissions: []Permission{
		{Resource: "*", Action: "*"},
	}}
	e.roles["operator"] = Role{Name: "operator", Permissions: []Permission{
		{Resource: "workload", Action: "read"}, {Resource: "workload", Action: "write"},
		{Resource: "node", Action: "read"}, {Resource: "node", Action: "write"},
	}}
	e.roles["developer"] = Role{Name: "developer", Permissions: []Permission{
		{Resource: "workload", Action: "read"}, {Resource: "workload", Action: "write"},
	}}
	e.roles["viewer"] = Role{Name: "viewer", Permissions: []Permission{
		{Resource: "workload", Action: "read"}, {Resource: "node", Action: "read"},
	}}
	return e
}

// AddRole adds a role.
func (e *Engine) AddRole(r Role) error {
	if r.Name == "" {
		return fmt.Errorf("role name required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.roles[r.Name]; ok {
		return fmt.Errorf("role exists")
	}
	e.roles[r.Name] = r
	return nil
}

// AddBinding adds a binding if valid.
func (e *Engine) AddBinding(b Binding) error {
	if b.Subject == "" || b.Role == "" {
		return fmt.Errorf("subject and role required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.roles[b.Role]; !ok {
		return fmt.Errorf("unknown role")
	}
	// prevent wildcard permission escalation via unknown role already handled
	e.bindings = append(e.bindings, b)
	return nil
}

// Decision is an authorization result.
type Decision struct {
	Allowed bool
	Reason  string
}

// Authorize evaluates a request.
func (e *Engine) Authorize(subject, resource, action, scope string) Decision {
	e.mu.RLock()
	defer e.mu.RUnlock()
	// find bindings for subject
	for _, b := range e.bindings {
		if b.Subject != subject {
			continue
		}
		role, ok := e.roles[b.Role]
		if !ok {
			continue
		}
		if !scopeAllowed(b.Scope, scope) {
			continue
		}
		for _, p := range role.Permissions {
			if (p.Resource == resource || p.Resource == "*") && (p.Action == action || p.Action == "*") {
				// wildcard permissions only allowed for admin role
				if (p.Resource == "*" || p.Action == "*") && b.Role != "admin" {
					continue
				}
				return Decision{Allowed: true, Reason: "allowed by role " + b.Role}
			}
		}
	}
	return Decision{Allowed: false, Reason: "no matching permission"}
}

func scopeAllowed(bindingScope, requestScope string) bool {
	if bindingScope == "*" {
		return true
	}
	return bindingScope == requestScope
}
