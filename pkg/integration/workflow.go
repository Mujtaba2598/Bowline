// Package integration provides additive integration adapters that compose
// existing Bowline components without modifying them.
package integration

import (
	"context"
	"fmt"

	"github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// Workflow validates and records a workload deployment attempt using only
// existing public interfaces. It does not execute anything. It holds a
// storage accessor by name (string) so callers pass a store reference that
// is safe to copy.
type Workflow struct {
	storeName string
}

// NewWorkflow creates a workflow bound to a named store.
func NewWorkflow(storeName string) *Workflow {
	return &Workflow{storeName: storeName}
}

// ValidateWorkload checks a workload can be accepted.
func (w *Workflow) ValidateWorkload(ctx context.Context, wl *v1.Workload) error {
	if wl == nil {
		return fmt.Errorf("workflow: workload is nil")
	}
	if wl.Metadata.Name == "" {
		return fmt.Errorf("workflow: workload name is required")
	}
	return nil
}

// ScheduleDecision is a placeholder that documents the contract. It is not
// wired to a real store in this additive package; callers integrate storage
// themselves without modifying this file.
func (w *Workflow) ScheduleDecision(ctx context.Context, alloc *v1.Allocation, wl *v1.Workload, res scheduler.Result) (string, bool, error) {
	if alloc == nil || wl == nil {
		return "", false, fmt.Errorf("workflow: allocation and workload required")
	}
	name := "alloc-" + alloc.Metadata.Name
	return name, res.Scheduled, nil
}
