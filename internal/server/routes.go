package server

import "net/http"

// registerRoutes registers every API route. Each route declares the RBAC
// resource and verb it requires.
func (s *Server) registerRoutes() {
	// Public and agent routes.
	s.addPublicRoute("GET", "/healthz", "Liveness probe", s.handleHealthz)
	s.addPublicRoute("GET", "/readyz", "Readiness probe", s.handleReadyz)
	s.addPublicRoute("GET", "/api/v1/version", "Server build version", s.handleVersion)
	s.addPublicRoute("POST", "/api/v1/auth/login", "Log in and obtain a session token", s.handleLogin)
	s.addPublicRoute("POST", "/api/v1/agents/register", "Register a node agent with a join token", s.handleAgentRegister)
	s.addAgentRoute("POST", "/api/v1/nodes/{name}/heartbeat", "Report node heartbeat, status, runtime usage and receive desired allocations", s.handleHeartbeat)
	s.addAgentRoute("POST", "/api/v1/nodes/{name}/allocations/{namespace}/{alloc}/status", "Report allocation lifecycle status and usage", s.handleAllocationStatus)
	s.addAgentRoute("POST", "/api/v1/nodes/{name}/allocations/{namespace}/{alloc}/logs", "Ship allocation log lines", s.handleAgentAllocationLogs)
	s.addAgentRoute("GET", "/api/v1/nodes/{name}/secrets/{namespace}/{secret}", "Read a secret (decrypted) for workload injection", s.handleAgentGetSecret)

	// Discovery and session.
	s.add("GET", "/api/v1", "API discovery", "system", "get", s.handleDiscovery)
	s.add("GET", "/api/v1/openapi.json", "OpenAPI description of the API", "system", "get", s.handleOpenAPI)
	s.add("GET", "/api/v1/auth/me", "Current user, roles and permissions", "system", "get", s.handleMe)
	s.add("POST", "/api/v1/auth/logout", "End the session (audited; tokens are stateless)", "system", "get", s.handleLogout)

	// Clusters.
	s.add("GET", "/api/v1/clusters", "List clusters", "clusters", "list", s.handleListClusters)
	s.add("POST", "/api/v1/clusters", "Create a cluster", "clusters", "create", s.handleCreateCluster)
	s.add("GET", "/api/v1/clusters/{name}", "Get a cluster", "clusters", "get", s.handleGetCluster)
	s.add("PUT", "/api/v1/clusters/{name}", "Update a cluster", "clusters", "update", s.handleUpdateCluster)
	s.add("DELETE", "/api/v1/clusters/{name}", "Delete an empty cluster", "clusters", "delete", s.handleDeleteCluster)
	s.add("GET", "/api/v1/clusters/{name}/join-token", "Read the agent join token (sensitive)", "access", "get", s.handleGetJoinToken)
	s.add("POST", "/api/v1/access/join-token/rotate", "Rotate the agent join token", "access", "update", s.handleRotateJoinToken)

	// Nodes.
	s.add("GET", "/api/v1/nodes", "List nodes", "nodes", "list", s.handleListNodes)
	s.add("GET", "/api/v1/nodes/{name}", "Get a node", "nodes", "get", s.handleGetNode)
	s.add("PATCH", "/api/v1/nodes/{name}", "Cordon, uncordon or label a node", "nodes", "update", s.handlePatchNode)
	s.add("DELETE", "/api/v1/nodes/{name}", "Delete a node that is not ready", "nodes", "delete", s.handleDeleteNode)

	// Workloads.
	s.add("GET", "/api/v1/workloads", "List workloads", "workloads", "list", s.handleListWorkloads)
	s.add("POST", "/api/v1/workloads", "Create a workload", "workloads", "create", s.handleCreateWorkload)
	s.add("POST", "/api/v1/workloads/validate", "Validate a workload manifest", "workloads", "create", s.handleValidateWorkload)
	s.add("GET", "/api/v1/workloads/{namespace}/{name}", "Get a workload", "workloads", "get", s.handleGetWorkload)
	s.add("PUT", "/api/v1/workloads/{namespace}/{name}", "Replace a workload", "workloads", "update", s.handleUpdateWorkload)
	s.add("PATCH", "/api/v1/workloads/{namespace}/{name}", "Scale a workload (replicas only)", "workloads", "patch", s.handlePatchWorkload)
	s.add("DELETE", "/api/v1/workloads/{namespace}/{name}", "Delete a workload", "workloads", "delete", s.handleDeleteWorkload)
	s.add("POST", "/api/v1/workloads/{namespace}/{name}/scale", "Scale a workload", "workloads", "update", s.handleScaleWorkload)
	s.add("GET", "/api/v1/workloads/{namespace}/{name}/logs", "Logs of all replicas of a workload", "logs", "get", s.handleWorkloadLogs)
	s.add("GET", "/api/v1/workloads/{namespace}/{name}/risk", "Deployment risk analysis of a workload", "intelligence", "get", s.handleWorkloadRisk)
	s.add("GET", "/api/v1/workloads/{namespace}/{name}/incident", "Incident summary of a workload", "intelligence", "get", s.handleWorkloadIncident)

	// Allocations.
	s.add("GET", "/api/v1/allocations", "List allocations", "allocations", "list", s.handleListAllocations)
	s.add("GET", "/api/v1/allocations/{namespace}/{name}", "Get an allocation", "allocations", "get", s.handleGetAllocation)
	s.add("GET", "/api/v1/allocations/{namespace}/{name}/logs", "Logs of an allocation", "logs", "get", s.handleAllocationLogs)
	s.add("GET", "/api/v1/allocations/{namespace}/{name}/diagnosis", "Failure diagnosis hypotheses for an allocation", "intelligence", "get", s.handleAllocationDiagnosis)

	// Events and logs.
	s.add("GET", "/api/v1/events", "List events", "events", "list", s.handleListEvents)
	s.add("GET", "/api/v1/logs", "Query log lines", "logs", "get", s.handleQueryLogs)
	s.add("GET", "/api/v1/logs/stream", "Follow log lines as a stream", "logs", "watch", s.handleStreamLogs)
	s.add("GET", "/api/v1/watch", "Watch resource changes as a stream", "events", "watch", s.handleWatch)

	// Scheduler.
	s.add("GET", "/api/v1/scheduler/policy", "Scheduling policy: filters, weights and strategies", "scheduler", "get", s.handleSchedulerPolicy)
	s.add("GET", "/api/v1/scheduler/decisions", "List persisted scheduling decisions", "scheduler", "list", s.handleListDecisions)
	s.add("GET", "/api/v1/scheduler/decisions/{namespace}/{name}", "Get a scheduling decision", "scheduler", "get", s.handleGetDecision)
	s.add("GET", "/api/v1/scheduler/explain", "Live explanation of the next placement for a workload", "scheduler", "get", s.handleExplainScheduling)
	s.add("POST", "/api/v1/scheduler/simulate", "Simulate placement without changing state", "scheduler", "create", s.handleSimulateScheduling)

	// Intelligence.
	s.add("GET", "/api/v1/intelligence/assessment", "Latest intelligence assessment", "intelligence", "get", s.handleIntelligenceAssessment)
	s.add("GET", "/api/v1/intelligence/forecast", "Resource and capacity forecasts", "intelligence", "get", s.handleIntelligenceForecast)
	s.add("GET", "/api/v1/intelligence/anomalies", "Detected anomalies", "intelligence", "get", s.handleIntelligenceAnomalies)
	s.add("GET", "/api/v1/intelligence/fragmentation", "Fragmentation analysis", "intelligence", "get", s.handleIntelligenceFragmentation)
	s.add("GET", "/api/v1/intelligence/risk", "Deployment risk of an existing workload", "intelligence", "get", s.handleIntelligenceRisk)
	s.add("POST", "/api/v1/intelligence/risk", "Deployment risk of a proposed manifest", "intelligence", "create", s.handleIntelligenceRiskProposed)
	s.add("GET", "/api/v1/intelligence/incidents", "Incident summary of a workload", "intelligence", "get", s.handleIntelligenceIncidents)
	s.add("POST", "/api/v1/intelligence/twin", "Digital twin simulation of infrastructure changes", "intelligence", "create", s.handleIntelligenceTwin)
	s.add("GET", "/api/v1/recommendations", "List recommendations and insights", "recommendations", "list", s.handleListRecommendations)
	s.add("GET", "/api/v1/recommendations/{namespace}/{name}", "Get a recommendation", "recommendations", "get", s.handleGetRecommendation)
	s.add("POST", "/api/v1/recommendations/{namespace}/{name}/dismiss", "Dismiss a recommendation", "recommendations", "update", s.handleDismissRecommendation)

	// Automation.
	s.add("GET", "/api/v1/automation/policies", "List automation policies", "automation", "list", s.handleListPolicies)
	s.add("POST", "/api/v1/automation/policies", "Create an automation policy", "automation", "create", s.handleCreatePolicy)
	s.add("GET", "/api/v1/automation/policies/{name}", "Get an automation policy", "automation", "get", s.handleGetPolicy)
	s.add("PUT", "/api/v1/automation/policies/{name}", "Update an automation policy", "automation", "update", s.handleUpdatePolicy)
	s.add("DELETE", "/api/v1/automation/policies/{name}", "Delete an automation policy", "automation", "delete", s.handleDeletePolicy)
	s.add("GET", "/api/v1/automation/actions", "List autonomous action records", "automation", "list", s.handleListActions)
	s.add("GET", "/api/v1/automation/approvals", "List approval requests", "approvals", "list", s.handleListApprovals)
	s.add("GET", "/api/v1/automation/approvals/{name}", "Get an approval request", "approvals", "get", s.handleGetApproval)
	s.add("POST", "/api/v1/automation/approvals/{name}/approve", "Approve and execute an action", "approvals", "update", s.handleApprove)
	s.add("POST", "/api/v1/automation/approvals/{name}/reject", "Reject an action", "approvals", "update", s.handleReject)
	s.add("GET", "/api/v1/automation/health", "Automation engine health", "automation", "get", s.handleAutomationHealth)

	// Access management.
	s.add("GET", "/api/v1/access/users", "List users", "access", "list", s.handleListUsers)
	s.add("POST", "/api/v1/access/users", "Create a user", "access", "create", s.handleCreateUser)
	s.add("GET", "/api/v1/access/users/{name}", "Get a user", "access", "get", s.handleGetUser)
	s.add("PUT", "/api/v1/access/users/{name}", "Update a user (display name, password, disabled)", "access", "update", s.handleUpdateUser)
	s.add("DELETE", "/api/v1/access/users/{name}", "Delete a user", "access", "delete", s.handleDeleteUser)
	s.add("GET", "/api/v1/access/roles", "List roles", "access", "list", s.handleListRoles)
	s.add("POST", "/api/v1/access/roles", "Create a role", "access", "create", s.handleCreateRole)
	s.add("GET", "/api/v1/access/roles/{name}", "Get a role", "access", "get", s.handleGetRole)
	s.add("PUT", "/api/v1/access/roles/{name}", "Update a role", "access", "update", s.handleUpdateRole)
	s.add("DELETE", "/api/v1/access/roles/{name}", "Delete a role", "access", "delete", s.handleDeleteRole)
	s.add("GET", "/api/v1/access/rolebindings", "List role bindings", "access", "list", s.handleListRoleBindings)
	s.add("POST", "/api/v1/access/rolebindings", "Create a role binding", "access", "create", s.handleCreateRoleBinding)
	s.add("GET", "/api/v1/access/rolebindings/{name}", "Get a role binding", "access", "get", s.handleGetRoleBinding)
	s.add("PUT", "/api/v1/access/rolebindings/{name}", "Update a role binding", "access", "update", s.handleUpdateRoleBinding)
	s.add("DELETE", "/api/v1/access/rolebindings/{name}", "Delete a role binding", "access", "delete", s.handleDeleteRoleBinding)
	s.add("GET", "/api/v1/access/audit", "Query audit records", "audit", "list", s.handleListAudit)

	// Secrets.
	s.add("GET", "/api/v1/secrets", "List secrets (metadata and key names only)", "secrets", "list", s.handleListSecrets)
	s.add("POST", "/api/v1/secrets", "Create a secret (encrypted at rest)", "secrets", "create", s.handleCreateSecret)
	s.add("GET", "/api/v1/secrets/{namespace}/{name}", "Get a secret (metadata and key names only)", "secrets", "get", s.handleGetSecret)
	s.add("PUT", "/api/v1/secrets/{namespace}/{name}", "Replace a secret's data", "secrets", "update", s.handleUpdateSecret)
	s.add("DELETE", "/api/v1/secrets/{namespace}/{name}", "Delete a secret", "secrets", "delete", s.handleDeleteSecret)

	// Metrics, runtime, system.
	s.routes = append(s.routes, routeInfo{Method: "GET", Pattern: "/metrics", Summary: "Prometheus metrics", Resource: "metrics", Verb: "get", Auth: "user"})
	s.mux.Handle("GET /metrics", s.wrapUser("metrics", "get", http.HandlerFunc(s.metrics.Handler().ServeHTTP)))
	s.add("GET", "/api/v1/metrics/cluster", "Live cluster metrics as JSON", "metrics", "get", s.handleClusterMetrics)
	s.add("GET", "/api/v1/metrics/history", "Metric history for charts", "metrics", "get", s.handleMetricHistory)
	s.add("GET", "/api/v1/runtime", "Runtime availability matrix across nodes", "runtime", "get", s.handleRuntimeOverview)
	s.add("GET", "/api/v1/system/info", "Server and component information", "system", "get", s.handleSystemInfo)
	s.add("GET", "/api/v1/system/health", "Detailed health checks", "system", "get", s.handleSystemHealth)
	s.add("GET", "/api/v1/system/controllers", "Controller status", "system", "get", s.handleSystemControllers)
	s.add("GET", "/api/v1/system/diagnostics", "Self-diagnostics checks", "system", "get", s.handleSystemDiagnostics)
	s.add("GET", "/api/v1/system/backup", "Download a consistent SQLite backup", "system", "create", s.handleBackup)
	s.add("GET", "/api/v1/config", "Sanitized server configuration", "config", "get", s.handleConfig)

	// Static dashboard fallback.
	s.mux.HandleFunc("/", s.serveStatic)
}
