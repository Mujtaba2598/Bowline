package integration_test

import (
	"context"
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/integration"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func TestWorkflowValidateNilWorkload(t *testing.T) {
	w := integration.NewWorkflow("bowline")
	if err := w.ValidateWorkload(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil workload")
	}
}

func TestWorkflowValidateWorkloadName(t *testing.T) {
	w := integration.NewWorkflow("bowline")
	if err := w.ValidateWorkload(context.Background(), &v1.Workload{}); err == nil {
		t.Fatal("expected error for empty name")
	}
}
