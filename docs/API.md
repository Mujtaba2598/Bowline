# Bowline REST API

Base URL: `http(s)://<host>:<port>`. All endpoints are under `/api/v1` unless noted. Request and response bodies are JSON (`Content-Type: application/json`). Timestamps are RFC 3339 UTC.

The running server publishes a machine-readable route list at `GET /api/v1/openapi.json` (method, path, summary, resource, verb, auth kind).

## Conventions

- **List responses**: `{"items": [ ... ]}`.
- **Single resources**: the object itself.
- **Errors**: non-2xx with `{"error": {"code": "NotFound", "message": "..."}}`. Common codes: `BadRequest`, `Unauthorized`, `Forbidden`, `NotFound`, `Conflict`, `ValidationFailed`, `RateLimited`, `Internal`.
- **Optimistic concurrency**: `PUT`/`PATCH` may include `metadata.resourceVersion`; a stale version returns `409 Conflict`. Omit it to force an update.
- **Auth**: `Authorization: Bearer <token>` for users, or `X-Bowline-Node: <node>` + `Authorization: Bearer <node-credential>` for agents. Public routes: `/healthz`, `/readyz`, `/api/v1/version`, `/api/v1/auth/login`, `/api/v1/agents/register`.
- **Namespaces**: most resources live in a namespace; list endpoints accept `?namespace=`. Default namespace is `default`. Nodes, clusters and agents are cluster-scoped.

### Resource examples

```json
{
  "apiVersion": "bowline.io/v1",
  "kind": "Workload",
  "metadata": {"name": "ticker", "namespace": "default"},
  "spec": {
    "runtime": "process",
    "command": ["sh", "-c", "i=0; while true; do i=$((i+1)); echo tick $i; sleep 1; done"],
    "replicas": 2,
    "restartPolicy": "Always",
    "schedulingStrategy": "balanced",
    "resources": {
      "requests": {"cpuMilli": 50, "memoryBytes": 16777216},
      "limits":   {"cpuMilli": 50, "memoryBytes": 16777216}
    }
  }
}
```

```json
{
  "apiVersion": "bowline.io/v1",
  "kind": "Workload",
  "metadata": {"name": "web", "namespace": "default"},
  "spec": {
    "runtime": "docker",
    "image": "nginx:1.27-alpine",
    "replicas": 2,
    "restartPolicy": "OnFailure",
    "healthCheck": {"type": "http", "port": 80, "httpPath": "/", "intervalSeconds": 10, "timeoutSeconds": 3, "failureThreshold": 3},
    "nodeSelector": {"zone": "eu-1"}
  }
}
```

---

## Public and health

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | Liveness: process is up |
| GET | `/readyz` | Readiness: storage and key subsystems are ready |
| GET | `/api/v1/version` | Build version, Go version, commit, uptime |
| GET | `/api/v1/openapi.json` | Route catalogue (authenticated) |

## Authentication (`/api/v1/auth`)

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/auth/login` | public | `{username, password}` → `{token, expiresAt, user:{name, roles, ...}}` |
| POST | `/auth/logout` | user | Revokes the current token |
| GET | `/auth/me` | user | Current user, roles and effective display name |

## Workloads (`/api/v1/workloads`)

| Method | Path | Description |
|---|---|---|
| GET | `/workloads?namespace=` | List workloads |
| POST | `/workloads` | Create (validated + defaulted) |
| POST | `/workloads/validate` | Validate a manifest without storing it |
| GET | `/workloads/{namespace}/{name}` | Get one |
| PUT | `/workloads/{namespace}/{name}` | Replace spec |
| PATCH | `/workloads/{namespace}/{name}` | Patch fields (`spec.replicas`, `spec.description`, …) |
| DELETE | `/workloads/{namespace}/{name}` | Delete workload and its allocations |
| POST | `/workloads/{namespace}/{name}/scale` | `{"replicas": N}` |
| GET | `/workloads/{namespace}/{name}/logs?tail=` | Recent log lines |
| GET | `/workloads/{namespace}/{name}/risk` | Current risk report (intelligence) |
| GET | `/workloads/{namespace}/{name}/incident` | Incident summary: facts, timeline, hypotheses, uncertainty |

`spec` fields: `runtime` (`process`|`docker`), `image` (docker only), `command` (process only; required), `args`, `env` map, `replicas` (0–1000; 0 is valid and stops everything), `resources.requests/limits {cpuMilli, memoryBytes, gpu}`, `restartPolicy` (`Always`|`OnFailure`|`Never`), `schedulingStrategy` (`balanced`|`binpack`), `priority` (0–1000), `nodeSelector` map, `affinity.nodeAffinity {required, preferred[{weight, matchLabels}]}`, `affinity.antiAffinity {topologyKey, required}`, `healthCheck {type: process|http, httpPath, port, intervalSeconds, timeoutSeconds, failureThreshold}`, `cluster`, `description`.

`status`: `phase` (`Pending`|`Running`|`Degraded`|`Failed`|`Stopped`), `replicas`, `readyReplicas`, `runningReplicas`, `pendingReplicas`, `failedReplicas`, `restartsTotal`, `observedGeneration`, `message`, `conditions`.

## Nodes (`/api/v1/nodes`)

| Method | Path | Description |
|---|---|---|
| GET | `/nodes?cluster=` | List nodes with capacity, allocatable, usage, runtimes |
| GET | `/nodes/{name}` | Get one |
| PATCH | `/nodes/{name}` | `{"unschedulable": true|false}` (cordon/uncordon), labels |
| DELETE | `/nodes/{name}` | Remove a node record |

Node `status`: `phase` (`Ready`|`NotReady`), `capacity`, `allocatable`, `usage`, `allocated` (reserved requests), `runtimes[{name, available, version, message}]`, `labels`, `addresses`, `heartbeatAt`, `registeredAt`, `agentVersion`, `allocations`.

## Allocations (`/api/v1/allocations`)

| Method | Path | Description |
|---|---|---|
| GET | `/allocations?namespace=&workload=&node=&phase=` | List allocations |
| GET | `/allocations/{namespace}/{name}` | Get one (PID, attempt, restartCount, exitCode, failureReason, node, resources) |
| GET | `/allocations/{namespace}/{name}/logs?tail=` | Allocation logs |
| GET | `/allocations/{namespace}/{name}/diagnosis` | Ranked hypotheses with evidence |

## Scheduler (`/api/v1/scheduler`)

| Method | Path | Description |
|---|---|---|
| GET | `/scheduler/policy` | Strategy, weights, current cluster utilization and reservations |
| GET | `/scheduler/decisions?namespace=&workload=` | Recent placement decisions |
| GET | `/scheduler/decisions/{namespace}/{name}` | One decision |
| GET | `/scheduler/explain?workload=<name>&namespace=&replica=` | Why a replica is (or is not) placed: candidates, scores, reason, duration |
| POST | `/scheduler/simulate` | `{"workload": "web", "namespace": "default", "replicas": 5, "excludeNodes": ["node-1"]}` → placements per replica, placed/unscheduled counts; writes nothing |

## Intelligence (`/api/v1/intelligence`)

| Method | Path | Description |
|---|---|---|
| GET | `/intelligence/assessment` | Latest snapshot: forecasts, demand, fragmentation, anomalies, utilization, timing/errors |
| GET | `/intelligence/forecast?node=&horizon=` | Node capacity/usage forecasts and time-to-saturation |
| GET | `/intelligence/fragmentation` | Per-node and cluster free/stranded resources, fragmentation flags |
| GET | `/intelligence/anomalies` | Recent anomalies (robust z-score ≥ 4) |
| GET | `/intelligence/incidents?workload=&namespace=` | Workload incident summaries |
| GET | `/intelligence/risk?workload=&namespace=` | Risk report |
| POST | `/intelligence/risk` | `{workload, namespace}` risk for an arbitrary question |
| POST | `/intelligence/twin` | Scenario simulation: `{changes:[{op, ...}]}` with ops `add-node`, `remove-node`, `drain-node`, `undrain-node`, `scale-workload`, `add-workload`. Returns before/after, placements, strategy, assumptions, uncertainty, `applied:false` |

Risk report shape: `{workload, namespace, score (0–100), level, factors[{name, weight, contribution, detail}], observed, decision, rationale, evidence, confidence, uncertainty, expectedOutcome, proposed}`.

## Recommendations (`/api/v1/recommendations`)

| Method | Path | Description |
|---|---|---|
| GET | `/recommendations?namespace=&status=&severity=` | List (open, dismissed, resolved) |
| GET | `/recommendations/{namespace}/{name}` | Get one |
| POST | `/recommendations/{namespace}/{name}/dismiss` | Dismiss with optional reason |

Each recommendation includes `kind`, `severity`, `title`, `summary`, `observed`, `decision`, `rationale`, `evidence`, `confidence`, `uncertainty`, `expectedOutcome`, `proposed`, and links to the target resource. IDs are stable hashes of the signal so repeated evaluation updates the same object.

## Automation (`/api/v1/automation`)

| Method | Path | Description |
|---|---|---|
| GET | `/automation/health` | Engine state: last evaluation, policy count, pending approvals, actions last hour, rate budget |
| GET/POST | `/automation/policies` | List / create policies |
| GET/PUT/DELETE | `/automation/policies/{name}` | Manage a policy |
| GET | `/automation/approvals?state=pending\|approved\|rejected\|expired\|executed&namespace=` | List approvals |
| GET | `/automation/approvals/{name}` | Get one |
| POST | `/automation/approvals/{name}/approve` | `{"reason": "..."}` → executes the action, returns updated approval |
| POST | `/automation/approvals/{name}/reject` | `{"reason": "..."}` → closes without action |
| GET | `/automation/actions?state=&namespace=` | Action history with result and before/after |

Policy spec: `{enabled, mode: enforce|observe, allowedActions[], requireApprovalFor[], maxActionsPerHour, maintenanceWindows[{days[], startUtc, endUtc}], excludedNamespaces[], failureThreshold, nodeFailureThreshold, approvalTtlMinutes, description}`.

Actions: `reschedule-allocation`, `cordon-node`, `drain-node`, `restart-workload`, `scale-workload`.

Approval status: `{state, decidedBy, decidedAt, reason, result, executedAt, expiresAt}`.

## Events (`/api/v1/events`)

`GET /events?namespace=&kind=&name=&reason=&type=&limit=&since=` → newest-first events with `reason`, `message`, `type` (`Normal`|`Warning`), `involvedObject{kind, namespace, name}`, `count`, `firstTimestamp`, `lastTimestamp`, `source`.

## Logs (`/api/v1/logs`)

| Method | Path | Description |
|---|---|---|
| GET | `/logs?namespace=&workload=&allocation=&node=&stream=&tail=&since=` | Query stored log lines (newest last) |
| GET | `/logs/stream?namespace=&workload=&allocation=&node=&tail=` | NDJSON live follow: new lines are pushed as they are ingested |

Stream record: `{"type":"line","line":{...}}`; heartbeats are sent while idle.

## Metrics and runtime

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/metrics/cluster` | Current cluster CPU/memory totals, per-node usage and reservation |
| GET | `/api/v1/metrics/history?kind=node\|workload\|allocation&name=&namespace=&minutes=` | Downsampled history for charts |
| GET | `/api/v1/runtime` | Runtimes seen across nodes with availability, versions and messages |
| GET | `/metrics` | Prometheus exposition (requires `metrics get`; viewers have it) |

## System (`/api/v1/system`)

| Method | Path | Description |
|---|---|---|
| GET | `/system/info` | Version, build, uptime, Go runtime, storage size, counts |
| GET | `/system/health` | Overall status and per-subsystem checks |
| GET | `/system/diagnostics` | Detailed checks with status, message, remediation hint |
| GET | `/system/controllers` | Controller status: last run, queue depth, reconcile counts, errors |
| GET | `/config` | Effective configuration with secrets redacted |
| GET | `/system/backup` | Consistent SQLite backup (`VACUUM INTO`) as a download |

## Watch stream (`/api/v1/watch`)

`GET /api/v1/watch?since=<revision>&kind=Workload&kind=Node&namespace=` returns `application/x-ndjson`:

```json
{"type":"ADDED","kind":"Workload","namespace":"default","name":"ticker","revision":42,"resourceVersion":7}
{"type":"HEARTBEAT","revision":42}
{"type":"RESYNC","reason":"revision history no longer available"}
```

- `since=0` requests a `RESYNC` hint and only future events (or history if retained).
- One `kind` query parameter may repeat. RBAC is checked per kind; unauthorised kinds yield `403`.
- Slow consumers are disconnected; reconnect with the last seen `revision`.

## Access and audit (`/api/v1/access`)

| Method | Path | Description |
|---|---|---|
| GET/POST | `/access/users` | List / create users (`{name, displayName, password, role?}`) |
| GET/PUT/DELETE | `/access/users/{name}` | Get / update (password, displayName, roles, disabled) / delete |
| GET/POST | `/access/roles` | List / create custom roles (`{name, description, rules:[{resources, verbs}]}`) |
| GET/PUT/DELETE | `/access/roles/{name}` | Manage custom roles (built-in roles are protected) |
| GET/POST | `/access/rolebindings` | List / create bindings (`{name, subjects:[{kind:"User", name}], roleRef:{kind:"Role", name}}`) |
| GET/PUT/DELETE | `/access/rolebindings/{name}` | Manage bindings |
| GET | `/access/audit?actor=&resource=&verb=&status=&limit=&since=` | Audit records |
| POST | `/access/join-token/rotate` | Rotate the agent join token (returns the new token once) |

## Clusters and secrets

| Method | Path | Description |
|---|---|---|
| GET/POST | `/clusters` | List / create clusters |
| GET/PUT/DELETE | `/clusters/{name}` | Manage a cluster (`spec.description`, `spec.region`, `spec.labels`; status aggregated) |
| GET | `/clusters/{name}/join-token` | Read the current join token (sensitive; requires `clusters get` + admin) |
| GET/POST | `/secrets?namespace=` | List (key names only) / create (`{name, namespace, type, data:{k:v}}`) |
| GET/PUT/DELETE | `/secrets/{namespace}/{name}` | Get metadata + key names / update data / delete |

Secret responses never contain plaintext or ciphertext; only `spec.keys` and metadata. Values are encrypted with AES-256-GCM before storage.

## Agent endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/api/v1/agents/register` | join token in body | `{token, name, cluster, labels, capacity, runtimes, version}` → `{node, credential, heartbeatIntervalSeconds, ...}` |
| POST | `/api/v1/nodes/{name}/heartbeat` | node credential | Agent status + usage/allocations; returns desired allocations and removals |
| POST | `/api/v1/nodes/{name}/status` | node credential | Out-of-band status update |
| POST | `/api/v1/nodes/{name}/allocations/{namespace}/{alloc}/logs` | node credential | Ship log lines (returns cursor/ack). `410 AllocationGone` tells the agent to drop cursors |

Node credentials are shown only once at registration; only their SHA-256 hash is stored.

## Go SDK and CLI

- Typed Go client: `pkg/sdk` (`sdk.New(sdk.Config{Server, Token, CACert, ...})`, `Login`, `CreateWorkload`, `ListNodes`, `Watch`, `Approve`, `Twin`, `DownloadBackup`, …; agent client `sdk.NewAgentClient`).
- CLI: `bowlinectl` wraps the same API; use `-o json|yaml|table`. Run `bowlinectl --help` for the full command list.
