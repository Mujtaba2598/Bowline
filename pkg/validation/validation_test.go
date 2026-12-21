package validation

import (
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func baseWorkload() *v1.Workload {
	return &v1.Workload{
		Metadata: v1.ObjectMeta{Name: "web", Namespace: v1.DefaultNamespace},
		Spec: v1.WorkloadSpec{
			Runtime:  v1.RuntimeProcess,
			Command:  []string{"sleep", "3600"},
			Replicas: 1,
		},
	}
}

func TestDefaultWorkload(t *testing.T) {
	w := &v1.Workload{Metadata: v1.ObjectMeta{Name: "web"}}
	DefaultWorkload(w)
	if w.APIVersion != v1.APIVersion || w.Kind != v1.KindWorkload {
		t.Fatalf("type meta not defaulted: %+v", w.TypeMeta)
	}
	if w.Metadata.Namespace != v1.DefaultNamespace {
		t.Fatalf("namespace = %q", w.Metadata.Namespace)
	}
	if w.Spec.Runtime != v1.RuntimeProcess || w.Spec.RestartPolicy != v1.RestartAlways || w.Spec.SchedulingStrategy != v1.StrategyBalanced {
		t.Fatalf("spec defaults wrong: %+v", w.Spec)
	}
	if w.Spec.Resources.Requests.CPU != 100 || w.Spec.Resources.Requests.Memory != 64*1024*1024 {
		t.Fatalf("resource defaults wrong: %+v", w.Spec.Resources.Requests)
	}
	// An image without an explicit runtime selects docker.
	img := &v1.Workload{Metadata: v1.ObjectMeta{Name: "x"}, Spec: v1.WorkloadSpec{Image: "nginx:1.27"}}
	DefaultWorkload(img)
	if img.Spec.Runtime != v1.RuntimeDocker {
		t.Fatalf("runtime = %q, want docker", img.Spec.Runtime)
	}
	// Limits below requests are raised to the request; negative limits are cleared.
	low := &v1.Workload{Metadata: v1.ObjectMeta{Name: "y"}, Spec: v1.WorkloadSpec{
		Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 500, Memory: 1 << 20}, Limits: v1.ResourceList{CPU: 100, Memory: 1}},
	}}
	DefaultWorkload(low)
	if low.Spec.Resources.Limits.CPU != 500 || low.Spec.Resources.Limits.Memory != 1<<20 {
		t.Fatalf("limits not raised: %+v", low.Spec.Resources.Limits)
	}
	// Health check defaults.
	hc := &v1.Workload{Metadata: v1.ObjectMeta{Name: "z"}, Spec: v1.WorkloadSpec{HealthCheck: &v1.HealthCheck{Type: "http", Port: 8080}}}
	DefaultWorkload(hc)
	if hc.Spec.HealthCheck.IntervalSeconds != 10 || hc.Spec.HealthCheck.TimeoutSeconds != 3 || hc.Spec.HealthCheck.FailureThreshold != 3 {
		t.Fatalf("health check defaults wrong: %+v", hc.Spec.HealthCheck)
	}
}

func fields(errs []FieldError) map[string]string {
	out := map[string]string{}
	for _, e := range errs {
		out[e.Field] = e.Message
	}
	return out
}

func TestValidateWorkload(t *testing.T) {
	valid := baseWorkload()
	DefaultWorkload(valid)
	if errs := ValidateWorkload(valid); len(errs) != 0 {
		t.Fatalf("valid workload rejected: %+v", errs)
	}

	cases := []struct {
		name  string
		mut   func(w *v1.Workload)
		field string
	}{
		{"bad name", func(w *v1.Workload) { w.Metadata.Name = "Bad_Name" }, "metadata.name"},
		{"missing command", func(w *v1.Workload) { w.Spec.Command = nil }, "spec.command"},
		{"image on process", func(w *v1.Workload) { w.Spec.Image = "nginx" }, "spec.image"},
		{"negative replicas", func(w *v1.Workload) { w.Spec.Replicas = -1 }, "spec.replicas"},
		{"too many replicas", func(w *v1.Workload) { w.Spec.Replicas = 1001 }, "spec.replicas"},
		{"bad restart policy", func(w *v1.Workload) { w.Spec.RestartPolicy = "Sometimes" }, "spec.restartPolicy"},
		{"bad strategy", func(w *v1.Workload) { w.Spec.SchedulingStrategy = "random" }, "spec.schedulingStrategy"},
		{"priority too high", func(w *v1.Workload) { w.Spec.Priority = 1001 }, "spec.priority"},
		{"limits below requests", func(w *v1.Workload) { w.Spec.Resources.Limits.CPU = 1; w.Spec.Resources.Requests.CPU = 500 }, "spec.resources.limits.cpuMilli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := baseWorkload()
			w.Spec.Resources = v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 100, Memory: 1 << 20}}
			DefaultWorkload(w)
			tc.mut(w)
			errs := ValidateWorkload(w)
			if len(errs) == 0 {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if _, ok := fields(errs)[tc.field]; !ok {
				t.Fatalf("expected error on %s, got %+v", tc.field, errs)
			}
		})
	}

	docker := &v1.Workload{Metadata: v1.ObjectMeta{Name: "api", Namespace: "default"}, Spec: v1.WorkloadSpec{Runtime: v1.RuntimeDocker, Replicas: 1}}
	DefaultWorkload(docker)
	if _, ok := fields(ValidateWorkload(docker))["spec.image"]; !ok {
		t.Fatalf("docker workload without image must fail on spec.image")
	}
	docker.Spec.Image = "nginx:1.27-alpine"
	if errs := ValidateWorkload(docker); len(errs) != 0 {
		t.Fatalf("valid docker workload rejected: %+v", errs)
	}
}

func TestValidateNameAndLabels(t *testing.T) {
	for _, ok := range []string{"a", "web-1", "my-app-2"} {
		if err := ValidateName("name", ok); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "Web", "bad_name", "-lead", "trail-", "has space", string(make([]byte, 64))} {
		if err := ValidateName("name", bad); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", bad)
		}
	}
	if errs := ValidateLabels("labels", map[string]string{"env": "prod", "topology.bowline.io/zone": "eu-1"}); len(errs) != 0 {
		t.Errorf("valid labels rejected: %+v", errs)
	}
	if errs := ValidateLabels("labels", map[string]string{"bad key!": "x"}); len(errs) == 0 {
		t.Errorf("invalid label key accepted")
	}
}

func TestValidatePolicy(t *testing.T) {
	valid := &v1.AutomationPolicySpec{
		Enabled: true, Mode: v1.PolicyModeEnforce,
		AllowedActions:     []string{v1.ActionRescheduleAllocation, v1.ActionCordonNode},
		RequireApprovalFor: []string{v1.ActionCordonNode},
		MaxActionsPerHour:  20, FailureThreshold: 3, ApprovalTTLMinutes: 60,
	}
	if errs := ValidatePolicy(valid); len(errs) != 0 {
		t.Fatalf("valid policy rejected: %+v", errs)
	}
	badMode := *valid
	badMode.Mode = "yolo"
	if errs := ValidatePolicy(&badMode); len(errs) == 0 {
		t.Errorf("invalid mode accepted")
	}
	unknownAction := *valid
	unknownAction.AllowedActions = []string{"drop-database"}
	if errs := ValidatePolicy(&unknownAction); len(errs) == 0 {
		t.Errorf("unknown action accepted")
	}
}
