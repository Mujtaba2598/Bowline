# Security Policy

## Reporting a vulnerability

Do not open a public issue for security problems. Use GitHub's private vulnerability reporting on this repository ("Security" → "Report a vulnerability") or contact the maintainers directly. Include the affected version/commit, reproduction steps, and impact. We aim to acknowledge within 3 working days and to fix confirmed issues before public disclosure.

## Supported versions

0.1.x is the only supported line at this time.

## Security documentation

The full threat model, authentication and authorization design, secrets handling, automation safety properties, hardening checklist and known limitations are in [docs/SECURITY.md](docs/SECURITY.md).

## Quick reminders for operators

- Run with TLS on any non-loopback network, and with `--client-ca` when node hosts are not equally trusted.
- Protect `--data-dir` (mode 0700): it holds the database, signing key, encryption key and join token.
- Change the generated admin password; rotate the join token after enrolling nodes.
- Review Access & Audit regularly; high-impact automation requires explicit approval in the default policy.
