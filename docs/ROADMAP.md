# Bowline Roadmap

Version 0.1 is the first release: a complete single-node-control-plane orchestrator with explainable scheduling, deterministic intelligence, approval-gated automation, a real agent, CLI, SDK and dashboard.

## 0.2 — Production hardening

- **Docker end-to-end verification** on a host with a live daemon (CI job with Docker-in-Docker), plus image pull policy, registry credentials from secrets, and container resource limits.
- **Secrets in workloads**: inject secret keys as environment variables or files at allocation start, with redaction in logs and API.
- **Self-service password change** and optional OIDC/LDAP authentication.
- **Namespace-scoped RBAC** and per-user API tokens for automation.
- **Separate stdout/stderr streams** for the process runtime (per-stream files and merged cursors).
- **Agent credential rotation** API and automatic expiry for join tokens.
- **Retention and compaction jobs** for samples, audit and logs, with configurable policies in the UI.

## 0.3 — Scale and resilience

- **High availability control plane**: leader election with a shared SQLite volume or an optional PostgreSQL backend.
- **Multi-cluster federation**: register remote Bowline control planes, view and place workloads across clusters, policy for failover — today the `Cluster` object only groups nodes.
- **Taints and tolerations**, topology spread constraints, minReadySeconds for rolling updates, PDB-style voluntary disruption budgets.
- **Workload kinds beyond long-running services**: one-shot jobs, cron jobs, daemon-style workloads.
- **Metrics ingestion**: optional Prometheus remote-write/read integration so intelligence can use existing metrics.

## 0.4 — Intelligence depth

- Learned baselines per workload class with seasonal adjustment, still deterministic and local.
- Root-cause correlation across node, allocation and workload events (dependency graph from labels and naming).
- Capacity planning reports and exportable risk summaries.
- What-if simulation for node failure and maintenance windows directly from the dashboard.
- Calibrated confidence reporting based on backtesting against observed history.

## 0.5 — Ecosystem

- Helm chart and Kubernetes operator to run the Bowline control plane itself.
- Terraform provider / Ansible collection for installation.
- Webhook and chat notifications for approvals and incidents (Slack, Teams, generic webhook).
- Plugin SDK for custom runtimes and automation actions.
- Public API versioning policy and generated OpenAPI clients.

## Non-goals

Bowline is not trying to be a general-purpose Kubernetes replacement, a service mesh, a CI system, or an LLM wrapper. It stays small, self-contained, explainable and honest about what it can verify.
