# Phase 7 — Threat Model

## Assets

- Workload definitions.
- Node credentials.
- Secrets.
- Audit logs.
- Configuration.

## Threats

- Unauthorized API access.
- Privilege escalation.
- Secret leakage.
- Path traversal.
- Invalid configuration.
- Supply chain compromise.

## Mitigations (new foundations)

- RBAC deny-by-default.
- Policy validation and fail-closed evaluation.
- Secret redaction and safe formatting.
- Audit redaction.
- Secure configuration validation.
- SBOM and dependency inventory.

## Residual risks

- No integration into existing execution paths yet.
- No persistent secret encryption implemented.
- No external vulnerability scan performed.