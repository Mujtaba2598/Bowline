# Phase 7 — Security Architecture

## Additive packages

- `pkg/securitypolicy` — policy definitions, validation, deterministic evaluation.
- `pkg/rbac` — deny-by-default RBAC engine with subjects, roles, permissions, bindings.
- `pkg/secretstore` — secret references, in-memory backend, redaction, safe formatting.
- `pkg/securityaudit` — structured audit events, writer interface, redaction.
- `pkg/secureconfig` — validation primitives, numeric boundaries, path safety, overflow checks.
- `pkg/supplychain` — dependency inventory, SBOM generation.
- `pkg/securitysdk` — developer-facing composition helpers.

## Security boundaries

- Auth decisions: pkg/securitypolicy + pkg/rbac.
- Secrets: pkg/secretstore redacts from String/GoString, never logs values.
- Audit: pkg/securityaudit redacts metadata, never records credentials.
- Config: pkg/secureconfig rejects invalid inputs, no silent permissive defaults.
- Supply chain: pkg/supplychain SBOM, dependency inventory, verification guidance.

## Known limitations

- No integration into existing APIs, controllers, runtimes, or workload execution.
- No persistent storage backends implemented.
- No cryptographic claimed protection unless later demonstrated.
- No proof of production deployment security.

## Governance

- All policy decisions are deterministic and fail-closed.
- Missing or unknown configurations are denied.
- Role bindings cannot be escalated accidentally.