# Phase 8 — Security Integration Gaps

## What is integrated and enforced today

- API authentication: JWT bearer tokens for users; node credential +
  X-Bowline-Node for agents; mTLS optional for agents.
- API authorization: per-route RBAC via `internal/auth.PolicyRule` and
  `Allowed()` enforced in `wrapUser` and `wrapAgent`.
- Audit: every authn/authz/secret/config/admin action writes to the
  audit table via `auditEvent`; secret values are not written (sanitize
  on read, audit message uses keys only).
- Secret encryption at rest: `auth.SecretBox` encrypts secret data; agent
  fetches decrypted via node-authenticated endpoint.
- Log redaction: agent writes `RedactValues` into runtime specs; process
  runtime redacts on-disk logs; agent redacts before shipping logs.
- Input validation: JSON unknown-field rejection, request size limit,
  validation of names, labels, secrets, workloads.
- Rate limiting: per-client-IP token bucket.
- Safe failure: strict isolation fails closed; unknown isolation levels
  fail; unknown runtime on agent fails start.

## What is NOT integrated today

- `pkg/rbac` is not used by the server; the server uses internal/auth.
- `pkg/securitypolicy` is not evaluated by runtime or controller; the
  runtime Spec carries `Isolation` but no security policy object.
- `pkg/secretstore` is not used by the server or agent; secrets use
  `auth.SecretBox` and the secret API.
- `pkg/securityaudit` is not used by the server; audit uses
  `storage.AppendAudit`.
- `pkg/secureconfig` is not used by handlers; validation uses
  `pkg/validation`.
- `pkg/supplychain` is documentation/helper only.
- `pkg/securitysdk` is a composition helper, not wired.

## Required existing-file changes for future integration (documented,
not applied)

1. `internal/server/middleware.go` or a new authorization wrapper could
   call `pkg/rbac.Engine.Authorize` for user routes, replacing or
   supplementing `internal/auth` RBAC. Risk: changing auth model.
2. `pkg/runtime/process.go` Start or a new wrapper could call
   `pkg/securitypolicy.Evaluate` before `applyProcessIsolation`. Risk:
   policy must be available per workload; currently Spec has no policy
   field.
3. `internal/agent/agent.go` startAllocation could use `pkg/secretstore`
   as the secret backend abstraction. Risk: replacing the existing
   GetSecretData flow.
4. `internal/server/handlers_auth.go` audit calls could use
   `pkg/securityaudit` to build and redact events. Risk: audit schema
   change.
5. `internal/server/handlers_resources.go` and other handlers could use
   `pkg/secureconfig` validators. Risk: validator surface change.

These are integration proposals only. No existing file has been modified.
