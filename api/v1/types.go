// Package v1 defines the Bowline resource API.
//
// Every resource is a JSON object with apiVersion, kind, metadata, spec and
// status. The same types are used by the API server, the scheduler, the
// controllers, the CLI, the Go SDK and the web dashboard.
package v1

import "time"

const (
	// APIVersion is the version string of this API group.
	APIVersion = "bowline.io/v1"

	KindCluster           = "Cluster"
	KindNode              = "Node"
	KindWorkload          = "Workload"
	KindAllocation        = "Allocation"
	KindSchedulerDecision = "SchedulerDecision"
	KindRecommendation    = "Recommendation"
	KindAutomationPolicy  = "AutomationPolicy"
	KindAutomationAction  = "AutomationAction"
	KindApproval          = "Approval"
	KindUser              = "User"
	KindRole              = "Role"
	KindRoleBinding       = "RoleBinding"
	KindSecret            = "Secret"
	KindEvent             = "Event"

	DefaultNamespace = "default"
	DefaultCluster   = "local"

	// Runtime names.
	RuntimeProcess = "process"
	RuntimeDocker  = "docker"

	// Node phases.
	NodeReady    = "Ready"
	NodeNotReady = "NotReady"

	// Workload phases.
	WorkloadPending  = "Pending"
	WorkloadRunning  = "Running"
	WorkloadDegraded = "Degraded"
	WorkloadFailed   = "Failed"

	// Allocation phases.
	AllocPending   = "Pending"
	AllocScheduled = "Scheduled"
	AllocStarting  = "Starting"
	AllocRunning   = "Running"
	AllocSucceeded = "Succeeded"
	AllocFailed    = "Failed"
	AllocLost      = "Lost"

	// Restart policies.
	RestartAlways    = "Always"
	RestartOnFailure = "OnFailure"
	RestartNever     = "Never"

	// Scheduling strategies.
	StrategyBalanced = "balanced"
	StrategyBinpack  = "binpack"

	// Automation policy modes.
	PolicyModeEnforce = "enforce"
	PolicyModeObserve = "observe"

	// Automation actions.
	ActionRescheduleAllocation = "reschedule-allocation"
	ActionCordonNode           = "cordon-node"
	ActionDrainNode            = "drain-node"
	ActionRestartWorkload      = "restart-workload"
	ActionScaleWorkload        = "scale-workload"

	// Recommendation kinds.
	RecForecast     = "forecast"
	RecAnomaly      = "anomaly"
	RecOptimization = "optimization"
	RecRisk         = "risk"
	RecHealth       = "health"
	RecIncident     = "incident"
	RecScheduling   = "scheduling"
	RecSecurity     = "security"

	// Severities.
	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"

	// Approval states.
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
	ApprovalExpired  = "expired"
	ApprovalExecuted = "executed"
	ApprovalFailed   = "failed"

	// Event types.
	EventNormal  = "Normal"
	EventWarning = "Warning"
	EventError   = "Error"

	// TCP topology labels.
	TopologyHostname = "kubernetes.io/hostname"
	TopologyZone     = "topology.bowline.io/zone"
	TopologyRack     = "topology.bowline.io/rack"
)

// TypeMeta is embedded by every resource.
type TypeMeta struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
}

// ObjectMeta holds identity and versioning information for a resource.
type ObjectMeta struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	UID             string            `json:"uid,omitempty"`
	ResourceVersion int64             `json:"resourceVersion,omitempty"`
	Generation      int64             `json:"generation,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Annotations     map[string]string `json:"annotations,omitempty"`
	CreatedAt       time.Time         `json:"createdAt,omitempty"`
	UpdatedAt       time.Time         `json:"updatedAt,omitempty"`
}

// Resource is implemented by every top-level Bowline resource.
type Resource interface {
	GetMeta() *ObjectMeta
}

// Condition is a standard status condition.
type Condition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason,omitempty"`
	Message            string    `json:"message,omitempty"`
	LastTransitionTime time.Time `json:"lastTransitionTime"`
}

// ResourceList describes compute resources. CPU is in millicores, memory is
// in bytes and GPU is a whole-device count.
type ResourceList struct {
	CPU    int64 `json:"cpuMilli"`
	Memory int64 `json:"memoryBytes"`
	GPU    int64 `json:"gpu,omitempty"`
}

// Add returns the component-wise sum of two resource lists.
func (r ResourceList) Add(o ResourceList) ResourceList {
	return ResourceList{CPU: r.CPU + o.CPU, Memory: r.Memory + o.Memory, GPU: r.GPU + o.GPU}
}

// Sub returns r minus o. Components can become negative; callers decide how
// to handle that.
func (r ResourceList) Sub(o ResourceList) ResourceList {
	return ResourceList{CPU: r.CPU - o.CPU, Memory: r.Memory - o.Memory, GPU: r.GPU - o.GPU}
}

// GTE reports whether r is at least o in every dimension.
func (r ResourceList) GTE(o ResourceList) bool {
	return r.CPU >= o.CPU && r.Memory >= o.Memory && r.GPU >= o.GPU
}

// IsZero reports whether all dimensions are zero.
func (r ResourceList) IsZero() bool {
	return r.CPU == 0 && r.Memory == 0 && r.GPU == 0
}

// ResourceRequirements describes requests and limits for a workload.
type ResourceRequirements struct {
	Requests ResourceList `json:"requests"`
	Limits   ResourceList `json:"limits,omitempty"`
}

// --- Cluster ---

type ClusterSpec struct {
	Description string            `json:"description,omitempty"`
	Region      string            `json:"region,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
}

type ClusterStatus struct {
	Health             string    `json:"health,omitempty"`
	NodeCount          int       `json:"nodeCount"`
	ReadyNodes         int       `json:"readyNodes"`
	WorkloadCount      int       `json:"workloadCount"`
	RunningAllocations int       `json:"runningAllocations"`
	CPUCapacityMilli   int64     `json:"cpuCapacityMilli"`
	CPUScheduledMilli  int64     `json:"cpuScheduledMilli"`
	MemoryCapacity     int64     `json:"memoryCapacityBytes"`
	MemoryScheduled    int64     `json:"memoryScheduledBytes"`
	Message            string    `json:"message,omitempty"`
	UpdatedAt          time.Time `json:"updatedAt,omitempty"`
}

type Cluster struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta    `json:"metadata"`
	Spec     ClusterSpec   `json:"spec"`
	Status   ClusterStatus `json:"status"`
}

func (c *Cluster) GetMeta() *ObjectMeta { return &c.Metadata }

// --- Node ---

type NodeSpec struct {
	Cluster       string            `json:"cluster,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	Unschedulable bool              `json:"unschedulable,omitempty"`
	CordonReason  string            `json:"cordonReason,omitempty"`
}

type RuntimeInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Available bool   `json:"available"`
	Message   string `json:"message,omitempty"`
}

type SystemInfo struct {
	OS               string `json:"os,omitempty"`
	Arch             string `json:"arch,omitempty"`
	KernelVersion    string `json:"kernelVersion,omitempty"`
	Hostname         string `json:"hostname,omitempty"`
	CPUModel         string `json:"cpuModel,omitempty"`
	CPUCount         int    `json:"cpuCount,omitempty"`
	TotalMemoryBytes int64  `json:"totalMemoryBytes,omitempty"`
	GPUCount         int    `json:"gpuCount,omitempty"`
	GPUVendor        string `json:"gpuVendor,omitempty"`
	AgentVersion     string `json:"agentVersion,omitempty"`
}

type NodeUsage struct {
	CPUUsedMilli    int64   `json:"cpuUsedMilli"`
	MemoryUsedBytes int64   `json:"memoryUsedBytes"`
	CPUPercent      float64 `json:"cpuPercent"`
	MemoryPercent   float64 `json:"memoryPercent"`
}

type NodeStatus struct {
	Phase        string        `json:"phase,omitempty"`
	Message      string        `json:"message,omitempty"`
	HeartbeatAt  time.Time     `json:"heartbeatAt,omitempty"`
	RegisteredAt time.Time     `json:"registeredAt,omitempty"`
	Capacity     ResourceList  `json:"capacity"`
	Allocatable  ResourceList  `json:"allocatable"`
	Allocated    ResourceList  `json:"allocated"`
	Usage        NodeUsage     `json:"usage"`
	Runtimes     []RuntimeInfo `json:"runtimes,omitempty"`
	SystemInfo   SystemInfo    `json:"systemInfo,omitempty"`
	Conditions   []Condition   `json:"conditions,omitempty"`
	AllocCount   int           `json:"allocationCount"`
	FailureCount int           `json:"consecutiveFailures,omitempty"`
}

type Node struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta `json:"metadata"`
	Spec     NodeSpec   `json:"spec"`
	Status   NodeStatus `json:"status"`
}

func (n *Node) GetMeta() *ObjectMeta { return &n.Metadata }

// Ready reports whether the node is ready and healthy enough to schedule.
func (n *Node) Ready() bool {
	return n.Status.Phase == NodeReady && !n.Spec.Unschedulable
}

// RuntimeAvailable reports whether a runtime is available on this node.
func (n *Node) RuntimeAvailable(name string) bool {
	for _, r := range n.Status.Runtimes {
		if r.Name == name && r.Available {
			return true
		}
	}
	return false
}

// --- Workload ---

type NodeAffinity struct {
	Required  map[string]string   `json:"required,omitempty"`
	Preferred []PreferredNodeTerm `json:"preferred,omitempty"`
}

type PreferredNodeTerm struct {
	Weight      int32             `json:"weight"`
	MatchLabels map[string]string `json:"matchLabels"`
}

type AntiAffinity struct {
	// TopologyKey is a node label key. Replicas of the same workload are
	// kept in different topology domains when Required is true. An empty key
	// means one replica per node.
	TopologyKey string `json:"topologyKey,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type Affinity struct {
	NodeAffinity *NodeAffinity `json:"nodeAffinity,omitempty"`
	AntiAffinity *AntiAffinity `json:"antiAffinity,omitempty"`
}

type HealthCheck struct {
	// Type is "process" (process liveness, default) or "http".
	Type             string `json:"type,omitempty"`
	HTTPPath         string `json:"httpPath,omitempty"`
	Port             int    `json:"port,omitempty"`
	IntervalSeconds  int    `json:"intervalSeconds,omitempty"`
	TimeoutSeconds   int    `json:"timeoutSeconds,omitempty"`
	FailureThreshold int    `json:"failureThreshold,omitempty"`
}

// SecretKeyRef selects one key from a Secret for injection into a workload's
// environment. Namespace defaults to the workload's namespace when empty.
type SecretKeyRef struct {
	Secret    string `json:"secret"`
	Namespace string `json:"namespace,omitempty"`
	Key       string `json:"key"`
}

type WorkloadSpec struct {
	Cluster            string                  `json:"cluster,omitempty"`
	Runtime            string                  `json:"runtime"`
	Image              string                  `json:"image,omitempty"`
	Command            []string                `json:"command,omitempty"`
	Args               []string                `json:"args,omitempty"`
	Env                map[string]string       `json:"env,omitempty"`
	SecretEnv          map[string]SecretKeyRef `json:"secretEnv,omitempty"`
	Replicas           int32                   `json:"replicas"`
	Resources          ResourceRequirements    `json:"resources"`
	RestartPolicy      string                  `json:"restartPolicy,omitempty"`
	NodeSelector       map[string]string       `json:"nodeSelector,omitempty"`
	Affinity           *Affinity               `json:"affinity,omitempty"`
	SchedulingStrategy string                  `json:"schedulingStrategy,omitempty"`
	Priority           int32                   `json:"priority,omitempty"`
	HealthCheck        *HealthCheck            `json:"healthCheck,omitempty"`
	Description        string                  `json:"description,omitempty"`
}

type WorkloadStatus struct {
	Phase              string      `json:"phase,omitempty"`
	ObservedGeneration int64       `json:"observedGeneration,omitempty"`
	Replicas           int32       `json:"replicas"`
	ReadyReplicas      int32       `json:"readyReplicas"`
	RunningReplicas    int32       `json:"runningReplicas"`
	PendingReplicas    int32       `json:"pendingReplicas"`
	FailedReplicas     int32       `json:"failedReplicas"`
	RestartsTotal      int32       `json:"restartsTotal"`
	Message            string      `json:"message,omitempty"`
	Conditions         []Condition `json:"conditions,omitempty"`
	LastTransitionAt   time.Time   `json:"lastTransitionAt,omitempty"`
}

type Workload struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta     `json:"metadata"`
	Spec     WorkloadSpec   `json:"spec"`
	Status   WorkloadStatus `json:"status"`
}

func (w *Workload) GetMeta() *ObjectMeta { return &w.Metadata }

// --- Allocation ---

type AllocationSpec struct {
	Workload      string                  `json:"workload"`
	Node          string                  `json:"node,omitempty"`
	Replica       int32                   `json:"replica"`
	Runtime       string                  `json:"runtime"`
	Image         string                  `json:"image,omitempty"`
	Command       []string                `json:"command,omitempty"`
	Args          []string                `json:"args,omitempty"`
	Env           map[string]string       `json:"env,omitempty"`
	SecretEnv     map[string]SecretKeyRef `json:"secretEnv,omitempty"`
	Resources     ResourceRequirements    `json:"resources"`
	RestartPolicy string                  `json:"restartPolicy"`
	HealthCheck   *HealthCheck            `json:"healthCheck,omitempty"`
	Priority      int32                   `json:"priority,omitempty"`
	RestartCount  int32                   `json:"restartCount,omitempty"`
	MaxRestarts   int32                   `json:"maxRestarts,omitempty"`
	ScheduledAt   *time.Time              `json:"scheduledAt,omitempty"`
	Cluster       string                  `json:"cluster,omitempty"`
}

type AllocationUsage struct {
	CPUUsedMilli    int64 `json:"cpuUsedMilli"`
	MemoryUsedBytes int64 `json:"memoryUsedBytes"`
	ProcessCount    int   `json:"processCount,omitempty"`
}

type FailureInfo struct {
	Reason     string    `json:"reason"`
	Message    string    `json:"message,omitempty"`
	ExitCode   *int      `json:"exitCode,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
	Node       string    `json:"node,omitempty"`
}

type AllocationStatus struct {
	Phase          string          `json:"phase"`
	Message        string          `json:"message,omitempty"`
	PID            int             `json:"pid,omitempty"`
	ContainerID    string          `json:"containerId,omitempty"`
	StartedAt      *time.Time      `json:"startedAt,omitempty"`
	FinishedAt     *time.Time      `json:"finishedAt,omitempty"`
	ExitCode       *int            `json:"exitCode,omitempty"`
	Health         string          `json:"health,omitempty"`
	FailureReason  string          `json:"failureReason,omitempty"`
	LastFailure    *FailureInfo    `json:"lastFailure,omitempty"`
	Usage          AllocationUsage `json:"usage"`
	RestartCount   int32           `json:"restartCount"`
	LastReportedAt time.Time       `json:"lastReportedAt,omitempty"`
	Attempt        int32           `json:"attempt,omitempty"`
}

type Allocation struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta       `json:"metadata"`
	Spec     AllocationSpec   `json:"spec"`
	Status   AllocationStatus `json:"status"`
}

func (a *Allocation) GetMeta() *ObjectMeta { return &a.Metadata }

// Active reports whether the allocation occupies resources on its node.
func (a *Allocation) Active() bool {
	switch a.Status.Phase {
	case AllocPending, AllocScheduled, AllocStarting, AllocRunning:
		return true
	}
	return false
}

// --- Scheduler decision ---

type ScoreBreakdown struct {
	Node         string             `json:"node"`
	Filtered     bool               `json:"filtered"`
	FilterReason string             `json:"filterReason,omitempty"`
	Score        float64            `json:"score"`
	Breakdown    map[string]float64 `json:"breakdown,omitempty"`
}

type SchedulerDecisionSpec struct {
	Allocation   string           `json:"allocation"`
	Workload     string           `json:"workload"`
	Namespace    string           `json:"namespace"`
	Replica      int32            `json:"replica"`
	Node         string           `json:"node,omitempty"`
	Scheduled    bool             `json:"scheduled"`
	Reason       string           `json:"reason,omitempty"`
	Strategy     string           `json:"strategy,omitempty"`
	Candidates   []ScoreBreakdown `json:"candidates,omitempty"`
	DurationUsec int64            `json:"durationUsec,omitempty"`
}

type SchedulerDecision struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta            `json:"metadata"`
	Spec     SchedulerDecisionSpec `json:"spec"`
}

func (d *SchedulerDecision) GetMeta() *ObjectMeta { return &d.Metadata }

// --- Intelligence ---

type Evidence struct {
	Source string `json:"source"`
	Metric string `json:"metric,omitempty"`
	Value  string `json:"value,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// DecisionRecord carries the explanation fields required for every important
// automated decision.
type DecisionRecord struct {
	Observed        string     `json:"observed"`
	Decision        string     `json:"decision"`
	Rationale       string     `json:"rationale"`
	Evidence        []Evidence `json:"evidence"`
	Confidence      float64    `json:"confidence"`
	Uncertainty     string     `json:"uncertainty"`
	ExpectedOutcome string     `json:"expectedOutcome"`
}

type RecommendationSpec struct {
	Kind              string     `json:"kind"`
	Severity          string     `json:"severity"`
	Title             string     `json:"title"`
	Summary           string     `json:"summary"`
	ResourceKind      string     `json:"resourceKind,omitempty"`
	ResourceNamespace string     `json:"resourceNamespace,omitempty"`
	ResourceName      string     `json:"resourceName,omitempty"`
	Observed          string     `json:"observed"`
	Decision          string     `json:"decision"`
	Rationale         string     `json:"rationale"`
	Evidence          []Evidence `json:"evidence"`
	Confidence        float64    `json:"confidence"`
	Uncertainty       string     `json:"uncertainty"`
	ExpectedOutcome   string     `json:"expectedOutcome"`
	EvidenceSignature string     `json:"evidenceSignature,omitempty"`
	ValidUntil        *time.Time `json:"validUntil,omitempty"`
}

type RecommendationStatus struct {
	State         string     `json:"state,omitempty"`
	DismissedBy   string     `json:"dismissedBy,omitempty"`
	DismissedAt   *time.Time `json:"dismissedAt,omitempty"`
	DismissReason string     `json:"dismissReason,omitempty"`
	FirstSeenAt   time.Time  `json:"firstSeenAt,omitempty"`
	LastRefreshed time.Time  `json:"lastRefreshedAt,omitempty"`
}

type Recommendation struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta           `json:"metadata"`
	Spec     RecommendationSpec   `json:"spec"`
	Status   RecommendationStatus `json:"status"`
}

func (r *Recommendation) GetMeta() *ObjectMeta { return &r.Metadata }

// --- Automation ---

type MaintenanceWindow struct {
	// Days holds three-letter weekday names (Mon..Sun). Empty means every day.
	Days     []string `json:"days,omitempty"`
	StartUTC string   `json:"startUtc"` // HH:MM
	EndUTC   string   `json:"endUtc"`   // HH:MM
}

type AutomationPolicySpec struct {
	Enabled              bool                `json:"enabled"`
	Mode                 string              `json:"mode"` // enforce | observe
	AllowedActions       []string            `json:"allowedActions"`
	RequireApprovalFor   []string            `json:"requireApprovalFor,omitempty"`
	MaxActionsPerHour    int                 `json:"maxActionsPerHour"`
	MaintenanceWindows   []MaintenanceWindow `json:"maintenanceWindows,omitempty"`
	ExcludedNamespaces   []string            `json:"excludedNamespaces,omitempty"`
	FailureThreshold     int                 `json:"failureThreshold,omitempty"`
	NodeFailureThreshold int                 `json:"nodeFailureThreshold,omitempty"`
	ApprovalTTLMinutes   int                 `json:"approvalTtlMinutes,omitempty"`
	Description          string              `json:"description,omitempty"`
}

type AutomationPolicyStatus struct {
	ActionsLastHour int        `json:"actionsLastHour"`
	LastEvaluatedAt *time.Time `json:"lastEvaluatedAt,omitempty"`
	LastActionAt    *time.Time `json:"lastActionAt,omitempty"`
	InMaintenance   bool       `json:"inMaintenanceWindow"`
}

type AutomationPolicy struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta             `json:"metadata"`
	Spec     AutomationPolicySpec   `json:"spec"`
	Status   AutomationPolicyStatus `json:"status"`
}

func (p *AutomationPolicy) GetMeta() *ObjectMeta { return &p.Metadata }

type ApprovalSpec struct {
	Action          string         `json:"action"`
	TargetKind      string         `json:"targetKind"`
	TargetNamespace string         `json:"targetNamespace,omitempty"`
	TargetName      string         `json:"targetName"`
	RequestedBy     string         `json:"requestedBy"`
	Trigger         string         `json:"trigger,omitempty"`
	Observed        string         `json:"observed"`
	Decision        string         `json:"decision"`
	Rationale       string         `json:"rationale"`
	Evidence        []Evidence     `json:"evidence,omitempty"`
	Confidence      float64        `json:"confidence,omitempty"`
	Uncertainty     string         `json:"uncertainty,omitempty"`
	ExpectedOutcome string         `json:"expectedOutcome,omitempty"`
	Parameters      map[string]any `json:"parameters,omitempty"`
	ExpiresAt       *time.Time     `json:"expiresAt,omitempty"`
}

type ApprovalStatus struct {
	State          string     `json:"state"`
	DecidedBy      string     `json:"decidedBy,omitempty"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	DecisionReason string     `json:"decisionReason,omitempty"`
	ExecutedAt     *time.Time `json:"executedAt,omitempty"`
	Result         string     `json:"result,omitempty"`
}

type Approval struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta     `json:"metadata"`
	Spec     ApprovalSpec   `json:"spec"`
	Status   ApprovalStatus `json:"status"`
}

func (a *Approval) GetMeta() *ObjectMeta { return &a.Metadata }

type AutomationActionSpec struct {
	Policy          string         `json:"policy"`
	Action          string         `json:"action"`
	Mode            string         `json:"mode"` // automatic | approval
	TargetKind      string         `json:"targetKind"`
	TargetNamespace string         `json:"targetNamespace,omitempty"`
	TargetName      string         `json:"targetName"`
	Trigger         string         `json:"trigger,omitempty"`
	Observed        string         `json:"observed"`
	Decision        string         `json:"decision"`
	Rationale       string         `json:"rationale"`
	Evidence        []Evidence     `json:"evidence,omitempty"`
	Confidence      float64        `json:"confidence,omitempty"`
	Uncertainty     string         `json:"uncertainty,omitempty"`
	ExpectedOutcome string         `json:"expectedOutcome,omitempty"`
	Parameters      map[string]any `json:"parameters,omitempty"`
}

type AutomationActionStatus struct {
	State      string     `json:"state"` // executed | pending-approval | failed | rejected
	Approval   string     `json:"approval,omitempty"`
	ExecutedAt *time.Time `json:"executedAt,omitempty"`
	Result     string     `json:"result,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type AutomationAction struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta             `json:"metadata"`
	Spec     AutomationActionSpec   `json:"spec"`
	Status   AutomationActionStatus `json:"status"`
}

func (a *AutomationAction) GetMeta() *ObjectMeta { return &a.Metadata }

// --- Access control ---

type PolicyRule struct {
	Resources []string `json:"resources"`
	Verbs     []string `json:"verbs"`
}

type RoleSpec struct {
	Description string       `json:"description,omitempty"`
	Rules       []PolicyRule `json:"rules"`
}

type Role struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta `json:"metadata"`
	Spec     RoleSpec   `json:"spec"`
}

func (r *Role) GetMeta() *ObjectMeta { return &r.Metadata }

type Subject struct {
	Kind string `json:"kind"` // User
	Name string `json:"name"`
}

type RoleRef struct {
	Kind string `json:"kind"` // Role
	Name string `json:"name"`
}

type RoleBindingSpec struct {
	Subjects []Subject `json:"subjects"`
	RoleRef  RoleRef   `json:"roleRef"`
}

type RoleBinding struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta      `json:"metadata"`
	Spec     RoleBindingSpec `json:"spec"`
}

func (r *RoleBinding) GetMeta() *ObjectMeta { return &r.Metadata }

type UserSpec struct {
	DisplayName  string `json:"displayName,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
}

type UserStatus struct {
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`
}

type User struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta `json:"metadata"`
	Spec     UserSpec   `json:"spec"`
	Status   UserStatus `json:"status"`
}

func (u *User) GetMeta() *ObjectMeta { return &u.Metadata }

type SecretSpec struct {
	// Type is an application-defined hint such as "opaque".
	Type string `json:"type,omitempty"`
	// Keys lists the key names stored in the secret. Values are not returned
	// by the API.
	Keys []string `json:"keys,omitempty"`
	// Ciphertext holds AES-256-GCM encrypted JSON data (nonce||ciphertext).
	Ciphertext string `json:"ciphertext,omitempty"`
}

type Secret struct {
	TypeMeta `json:",inline"`
	Metadata ObjectMeta `json:"metadata"`
	Spec     SecretSpec `json:"spec"`
}

func (s *Secret) GetMeta() *ObjectMeta { return &s.Metadata }

// --- Events, audit, logs, metrics ---

type Event struct {
	ID        int64             `json:"id"`
	Type      string            `json:"type"`
	Reason    string            `json:"reason"`
	Message   string            `json:"message"`
	Severity  string            `json:"severity"`
	Source    string            `json:"source"`
	Actor     string            `json:"actor,omitempty"`
	Kind      string            `json:"kind"`
	Namespace string            `json:"namespace,omitempty"`
	Name      string            `json:"name"`
	Labels    map[string]string `json:"labels,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

type AuditRecord struct {
	ID         int64     `json:"id"`
	Time       time.Time `json:"time"`
	Actor      string    `json:"actor"`
	ActorType  string    `json:"actorType"`
	Verb       string    `json:"verb"`
	Resource   string    `json:"resource"`
	Namespace  string    `json:"namespace,omitempty"`
	Name       string    `json:"name,omitempty"`
	Result     string    `json:"result"`
	StatusCode int       `json:"statusCode"`
	IP         string    `json:"ip,omitempty"`
	RequestID  string    `json:"requestId,omitempty"`
	TraceID    string    `json:"traceId,omitempty"`
	Message    string    `json:"message,omitempty"`
}

type LogLine struct {
	ID         int64     `json:"id,omitempty"`
	Allocation string    `json:"allocation"`
	Workload   string    `json:"workload,omitempty"`
	Namespace  string    `json:"namespace,omitempty"`
	Node       string    `json:"node,omitempty"`
	Stream     string    `json:"stream"` // stdout | stderr | system
	Message    string    `json:"message"`
	Timestamp  time.Time `json:"timestamp"`
}

type MetricSample struct {
	ID                 int64     `json:"id,omitempty"`
	Timestamp          time.Time `json:"timestamp"`
	Kind               string    `json:"kind"` // node | allocation | cluster
	Name               string    `json:"name"`
	Namespace          string    `json:"namespace,omitempty"`
	CPUUsedMilli       int64     `json:"cpuUsedMilli"`
	MemoryUsedBytes    int64     `json:"memoryUsedBytes"`
	CPUPercent         float64   `json:"cpuPercent"`
	MemoryPercent      float64   `json:"memoryPercent"`
	CPURequestMilli    int64     `json:"cpuRequestMilli,omitempty"`
	MemoryRequestBytes int64     `json:"memoryRequestBytes,omitempty"`
}

// Change is a watch-stream change record.
type Change struct {
	Revision  int64     `json:"revision"`
	Type      string    `json:"type"` // ADDED | MODIFIED | DELETED
	Kind      string    `json:"kind"`
	Namespace string    `json:"namespace,omitempty"`
	Name      string    `json:"name,omitempty"`
	Object    string    `json:"object,omitempty"` // raw JSON for resource changes
	Event     *Event    `json:"event,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// --- List envelopes ---

type List[T any] struct {
	APIVersion      string `json:"apiVersion"`
	Kind            string `json:"kind"`
	ResourceVersion int64  `json:"resourceVersion,omitempty"`
	Items           []T    `json:"items"`
}
