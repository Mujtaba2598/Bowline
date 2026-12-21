# Bowline Security

## Reporting a vulnerability

Please do not open a public issue for security problems. Use GitHub's private vulnerability reporting ("Security" → "Report a vulnerability") on the repository, or contact the maintainers directly. Include the version/commit, reproduction steps and impact. We aim to acknowledge within 3 working days and fix confirmed issues before public disclosure.

## Supported versions

| Version | Supported |
|---|---|
| 0.1.x | Yes (first release) |
| earlier | No |

## Threat model

Bowline assumes:

- The control plane host and data directory are trusted. Anyone with read access to `<data-dir>` can read the SQLite database, signing key, secrets encryption key and agent credential hashes, and can impersonate users.
- Node hosts are semi-trusted: a node can only report on and receive workloads assigned to its own node name, using its own credential.
- The network between users/browsers and the control plane, and between agents and the control plane, is untrusted unless TLS is enabled. **Run with `--tls-cert/--tls-key` on any non-loopback network, and with `--client-ca` when node hosts are not equally trusted.**
- Operators are trusted to approve or reject actions, but their actions are audited and the automation engine will not silently override explicit operator state (cordon, drain, scale, delete).

Out of scope for 0.1: multi-tenant isolation between users in different namespaces (RBAC is global by resource/verb, not per-namespace), protection against a malicious node running a workload outside the agent, and supply-chain integrity of workload images.

## Authentication

### Users
- Passwords are hashed with scrypt (random 16-byte salt, N=32768, r=8, p=1) and compared in constant time. Minimum password length is enforced at creation.
- Sessions are JWT (HS256) signed with a random key generated at first start and persisted in the database (`meta`), or supplied via `BOWLINE_JWT_SECRET`. Tokens carry user, role and a token ID; default lifetime 12 hours (`--token-ttl`).
- Logout revokes the token ID; disabling a user, changing a password or deleting a user invalidates all earlier tokens through a per-user validity timestamp.
- The admin account is created on first start. If `--admin-password` is omitted, a random password is generated and written to `<data-dir>/admin-password` with mode 0600. Change it after first login (admins can reset any user's password).
- Login endpoints are covered by the per-client rate limiter. Password failures are audited.

### Agents
- Registration requires the cluster join token, sent in the request body (never in the URL). Only a hash of the join token is stored; comparison is constant time. `POST /api/v1/agents/register` is the only public agent route.
- A successful registration returns a random 256-bit node credential. Only its SHA-256 hash is stored (`node_credentials`). Agents send `X-Bowline-Node` and the credential; the server verifies it per request and binds the request to that node only.
- Rotating the join token (`POST /api/v1/access/join-token/rotate`) invalidates the old token for new registrations; existing node credentials keep working. Removing a node record invalidates its credential for API use; agents with the old credential get `404` and must re-register with the current join token.
- Agents never accept inbound connections. mTLS is supported: `--client-ca` on the server makes it require a verified client certificate on agent routes; agents pass `--cert/--key/--cacert`.

## Authorization (RBAC)

- Every user route and every agent route is wrapped with `wrapUser(resource, verb, ...)` or `wrapAgent`.
- Built-in roles:
  - `cluster-admin` — `*` on `*`.
  - `operator` — read on all resources, write on workloads, nodes (cordon), automation approvals/policies, recommendations, scheduler, intelligence; no access to users, roles, bindings, secrets, cluster join tokens, backups or config.
  - `viewer` — read-only on workloads, nodes, allocations, events, logs, clusters, metrics, runtime, system, config, scheduler, intelligence, recommendations, automation, approvals.
- Users, roles, role bindings, secrets, join tokens, config and backups are restricted to `cluster-admin`.
- Custom roles and bindings are supported; built-in roles cannot be modified or deleted. A user's roles come from their `spec.roles` and matching bindings.
- Denials return `403` and are written to the audit log with actor, verb, resource and source IP.

## Secrets

- Secret values are encrypted before storage with AES-256-GCM. The key is generated on first start and stored in `<data-dir>` (mode 0600), or supplied via `BOWLINE_ENCRYPTION_KEY` (base64, 32 bytes). The nonce is random per encryption and stored with the ciphertext.
- The encryption key is never stored in the database. Backups of the database alone do not expose secret plaintext.
- API responses are sanitized: list/get/create/update return only metadata and key names (`spec.keys`), never values or ciphertext. Tests assert that neither plaintext nor the word `ciphertext` appears in responses.
- Config and system endpoints redact all sensitive values (passwords, tokens, keys).
- **Update:** secrets can now be injected into workloads as environment variables via `spec.secretEnv`. Values are fetched by the agent at allocation start and are not stored in allocation specs or returned by the API. Log redaction is not yet implemented.

## Transport and HTTP hardening

- Optional TLS (`--tls-cert`, `--tls-key`). The dashboard and API are served from the same origin; there is no permissive CORS configuration.
- Security headers on static responses: strict Content-Security-Policy (`default-src 'self'`, no inline script), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`.
- Per-client token bucket rate limiting (`--rate-limit`, `--rate-burst`) with `429` and `Retry-After`; identity is the authenticated user or agent when available, else the remote address.
- Request bodies are size-limited; JSON decoding is strict about unknown fields on manifests where appropriate (`DisallowUnknownFields` for twin and manifest apply).
- Request IDs are generated per request and returned in `X-Request-Id`; logs never include passwords, tokens, secret values or the encryption key.
- Server has read/write/idle timeouts; panic recovery returns `500` without leaking internals.

## Auditability

- Mutating user requests (POST/PUT/PATCH/DELETE), approvals/rejections, secret access, login failures and every `403` are written to `audit_logs` with timestamp, actor, actor kind, verb, resource, namespace, name, status code, source IP and a short detail. The dashboard's Access & Audit page and `bowlinectl get audit` expose them.
- Every automation execution produces an `AutomationAction` with observed signal, decision, rationale and result, plus an event; approvals record who decided, when and why.
- Events provide a second, resource-scoped timeline for operational changes.

## Automated operations safety

- Default policy: only `reschedule-allocation` is automatic; `cordon-node`, `drain-node`, `restart-workload`, `scale-workload` require operator approval.
- Approvals expire (default 60 minutes) and are deduplicated per target/action/condition; a user's manual changes (cordon, drain, scale, delete) are never overwritten by automation without a new approval.
- Actions are executed only if their preconditions still hold at execution time; failures are recorded on the approval/action rather than retried blindly.
- `maxActionsPerHour` and maintenance windows limit blast radius; `mode: observe` lets teams evaluate recommendations without any execution.
- Only `cluster-admin` and `operator` can approve. Viewers cannot mutate approvals (tested).

## Hardening checklist for operators

1. Set a strong `--admin-password` or read the generated one from `<data-dir>/admin-password` and rotate it.
2. Enable TLS; use `--client-ca` and agent certificates when nodes are on an untrusted network.
3. Restrict filesystem permissions on `--data-dir` to the service user (0700); it contains the database, keys and join token.
4. Set `BOWLINE_JWT_SECRET` and `BOWLINE_ENCRYPTION_KEY` from a secret manager when running ephemeral containers with a persistent volume.
5. Rotate the join token after adding nodes (`bowlinectl rotate-join-token` or the Clusters page).
6. Review Access & Audit regularly; disable unused users; create least-privilege custom roles.
7. Take backups via `GET /api/v1/system/backup` or `bowlinectl backup`; store the encryption key separately if you need to decrypt secrets from a restored database.
8. Keep the control plane on a private network or behind an authenticating reverse proxy; do not expose it directly to the internet.

## Known security limitations in 0.1

- RBAC is by resource type and verb, not namespace-scoped.
- The rate limiter and token revocation list are per-process (single control-plane replica only).
- No audit log tamper-evidence (hash chain) or external shipping yet.
- Join token does not expire automatically; rotate it manually.
- No self-service password change for non-admin users.
- Secrets are consumable by workloads as environment variables via `spec.secretEnv`; secret values are redacted in shipped and on-disk logs.
- Agent credential rotation is tied to node removal/re-registration; there is no separate rotate-credential API yet.

## Dependency and build hygiene

- Dependencies are pinned in `go.mod`/`go.sum` and `web/package-lock.json`; CI runs `go vet`, unit/integration tests with `-race`, frontend typecheck/lint/tests/build, and builds with the Go race detector available.
- The dashboard bundle has no third-party chart, analytics or telemetry scripts; CSP blocks inline scripts.
