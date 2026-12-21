# Troubleshooting

Start with `bowlinectl diagnostics` and the System page in the dashboard; most problems are reported there with a remediation hint.

## The server does not start

- **`address already in use`** — another process is on `--listen`. Change the port or stop the other process.
- **`permission denied` on the data directory** — the service user cannot write `--data-dir`. Fix ownership (the directory must be writable; it stores the database and keys).
- **TLS errors** — `--tls-cert` and `--tls-key` must both be set and match; check certificate validity with `openssl x509 -in server.crt -noout -dates`.

## I cannot log in

- If `--admin-password` was not set, the initial password is in `<data-dir>/admin-password`.
- Too many failed attempts return `429`; wait for the rate limit window (`--rate-limit`, default 200/s sustained, burst 400).
- If the admin password is lost, stop the server, remove `admin-password` from the data directory **and** reset the admin user (there is no CLI reset in 0.1; use a backup or recreate the database). Plan credentials carefully in production.

## The agent registers but stays NotReady / disappears

- **Join token mismatch** — the agent logs `join token rejected`; read the current token with `bowlinectl join-token` (admin) and restart the agent with it.
- **Node name collision** — two agents with the same `--name` overwrite each other's credential. Use unique names (default is hostname).
- **Clock skew / TLS** — with `--client-ca`, an agent without a valid client certificate is rejected; check the agent log for TLS handshake errors.
- **Heartbeat timeout** — the node is marked `NotReady` after `--node-timeout` (default 15s) without a heartbeat. Check network connectivity and the agent process.

## A workload stays Pending

`bowlinectl explain <workload>` shows the reason per replica. Common causes:

| Reason | Meaning / fix |
|---|---|
| `no ready nodes` | Start an agent or check node phase |
| `insufficient cpu/memory` | Requests exceed allocatable capacity; lower requests, scale, or add a node (`bowlinectl twin add-node ...` to preview) |
| `runtime not available` | The workload requires `docker` but no node reports Docker as available (see the error in `bowlinectl get nodes -o yaml`); use `process` or install Docker |
| `no node matches nodeSelector/affinity` | Check labels with `bowlinectl get nodes -o yaml` |
| `anti-affinity` | Required anti-affinity prevents two replicas on the same node; add nodes or relax it |
| `port conflict` | Another allocation is using the same HTTP health-check port on every candidate node |
| `cluster mismatch` | Workload `spec.cluster` does not match the node's cluster |

## Docker workloads fail even though Docker is installed

Check `bowlinectl get nodes -o yaml` for the docker runtime message. The agent probes Docker by connecting to the daemon; common causes: daemon not running, the agent user lacks permission on `/var/run/docker.sock`, or `docker` CLI is not in the agent's `PATH`. Run the agent with access to the socket. In the release VM there was no Docker daemon; Docker paths are unit-tested for error handling, not against a live daemon.

## A workload restarts repeatedly

- Inspect the allocation logs (`bowlinectl logs <workload> --allocation <allocation>` or `bowlinectl describe allocation <ns>/<name>`) and run `bowlinectl diagnose <allocation>`; the diagnosis lists likely causes with evidence (exit code, OOM, health-check failures).
- Exit code 137 = killed by SIGKILL (OOM killer or manual kill); 143 = SIGTERM; 127 = command not found (check `spec.command`); 126 = not executable.
- For `restartPolicy: Never`, a failed allocation is **not** restarted; the workload phase becomes `Failed` and automation may create a `reschedule-allocation` action per policy.
- Backoff grows with each restart (capped). Fix the root cause; the allocation recovers automatically when it starts succeeding.

## Logs are missing

- Process runtime logs are written by the agent to a per-allocation file and shipped on heartbeats; allow a couple of heartbeats (2–4s) after output is produced.
- The process runtime merges stdout and stderr; those lines have stream `combined`.
- Logs are capped by `--max-log-lines`/internal retention (default 5000 lines); older lines are trimmed.
- If the agent was restarted, log cursors persist in its data directory; if the control plane was down, the agent retries shipping.

## Approval is not created for a failed node

- Automation evaluates every 5 seconds. A node must be `NotReady` for `nodeFailureThreshold` evaluations (default 2) before an approval is proposed.
- Check the Automation page in the dashboard (engine health, pending approvals) or `bowlinectl get approvals` / `bowlinectl get actions`, and the active policy (`bowlinectl get policies -o yaml`): the action must be in `allowedActions`, the namespace not excluded, mode must be `enforce`, and the hourly budget not exhausted. In `observe` mode only a recommendation is produced.
- Approvals expire after `approvalTtlMinutes` (default 60); expired approvals are closed automatically.

## Approval exists but the action did not change anything

Open the approval (`bowlinectl get approvals -o yaml`): `status.result` explains the outcome. The executor re-checks preconditions at execution time, so if an operator already cordoned/scaled/deleted the target, the action records that it was unnecessary or no longer applicable.

## Watch/log streams disconnect

- Reverse proxies must disable response buffering for `/api/v1/watch` and `/api/v1/logs/stream`, and allow long-lived connections (see [DEPLOYMENT.md](DEPLOYMENT.md)).
- Watch clients reconnect with the last seen revision; a `RESYNC` message means history was rotated and the client should reload its queries (the dashboard does this automatically).
- A `403` on watch for one kind means your role lacks `watch` on that resource.

## Database or disk

- `database is locked` under heavy load is transient with WAL; if persistent, check disk space and that only one server process uses the data directory.
- Monitor database size in the System page; logs, events, samples and audit have retention trims driven by the TTL controller.

## Nothing works and I need data out

- `bowlinectl backup -f backup.db` works as long as the server is healthy enough to answer. The backup is a regular SQLite database; inspect it with `sqlite3`.
- The server's own log (`--log-level debug`) plus `bowlinectl diagnostics -o yaml` contain the information needed for a bug report.
