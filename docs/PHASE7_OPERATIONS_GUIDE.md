# Phase 7 — Operations Guide

## RBAC

- Use deny-by-default engine.
- Bind subjects to roles with scope restrictions.
- Unknown roles and invalid bindings are rejected.

## Secrets

- Never log secret values.
- Use references, not plaintext, in configurations.
- Redact audit metadata.

## Policy

- Validate policies before use.
- Fail closed on invalid or unknown policies.

## Configuration

- Validate all inputs.
- Reject NaN, infinity, overflow, and path traversal.

## Supply chain

- Generate SBOMs.
- Run `go mod verify`.
- Review dependencies.