# Phase 8 — Release Checklist

- [ ] gofmt clean
- [ ] go vet ./... clean
- [ ] go build ./... clean
- [ ] go test ./... pass
- [ ] go test -race ./... pass
- [ ] frontend typecheck, lint, tests, build pass
- [ ] Integration matrix reviewed and gaps accepted
- [ ] Strict isolation decision documented (implemented? no -> not v1.0)
- [ ] HA decision documented (multi-instance? no -> not v1.0)
- [ ] PostgreSQL backend decision documented (no driver in go.mod -> not v1.0)
- [ ] Backup/restore validated end-to-end
- [ ] Security foundations integrated or explicitly deferred
- [ ] Metrics cardinality reviewed
- [ ] Upgrade/rollback procedure documented and tested
- [ ] Operational runbook exists
- [ ] Security hardening guide exists
- [ ] Release notes and known limitations published
- [ ] Version bump approved
- [ ] Release artifact built and attested
- [ ] Changelog updated
- [ ] No uncommitted secrets or credentials

Current status: many items incomplete. No release should be cut.
