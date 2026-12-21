package storage

import (
	"crypto/rand"
	"encoding/hex"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// NewUID returns a random RFC 4122 version 4 UUID string.
func NewUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failures are unrecoverable; fall back to a fixed prefix
		// so the process does not silently continue with predictable IDs.
		panic("storage: crypto/rand failed: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[0:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" + hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" + hex.EncodeToString(b[10:16])
}

// Typed accessors for every resource kind.
var (
	Clusters           = NewAccessor(v1.KindCluster, func() *v1.Cluster { return &v1.Cluster{} })
	Nodes              = NewAccessor(v1.KindNode, func() *v1.Node { return &v1.Node{} })
	Workloads          = NewAccessor(v1.KindWorkload, func() *v1.Workload { return &v1.Workload{} })
	Allocations        = NewAccessor(v1.KindAllocation, func() *v1.Allocation { return &v1.Allocation{} })
	SchedulerDecisions = NewAccessor(v1.KindSchedulerDecision, func() *v1.SchedulerDecision { return &v1.SchedulerDecision{} })
	Recommendations    = NewAccessor(v1.KindRecommendation, func() *v1.Recommendation { return &v1.Recommendation{} })
	AutomationPolicies = NewAccessor(v1.KindAutomationPolicy, func() *v1.AutomationPolicy { return &v1.AutomationPolicy{} })
	AutomationActions  = NewAccessor(v1.KindAutomationAction, func() *v1.AutomationAction { return &v1.AutomationAction{} })
	Approvals          = NewAccessor(v1.KindApproval, func() *v1.Approval { return &v1.Approval{} })
	Users              = NewAccessor(v1.KindUser, func() *v1.User { return &v1.User{} })
	Roles              = NewAccessor(v1.KindRole, func() *v1.Role { return &v1.Role{} })
	RoleBindings       = NewAccessor(v1.KindRoleBinding, func() *v1.RoleBinding { return &v1.RoleBinding{} })
	Secrets            = NewAccessor(v1.KindSecret, func() *v1.Secret { return &v1.Secret{} })
)

// KindNamespaceScoped reports whether a kind lives in namespaces.
func KindNamespaceScoped(kind string) bool {
	switch kind {
	case v1.KindWorkload, v1.KindAllocation, v1.KindSchedulerDecision, v1.KindRecommendation,
		v1.KindAutomationPolicy, v1.KindAutomationAction, v1.KindApproval, v1.KindSecret:
		return true
	}
	return false
}
