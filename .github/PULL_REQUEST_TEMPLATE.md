## Summary

What changed and why.

## Verification

Commands run (paste output or describe):

- [ ] `gofmt -l cmd internal pkg api`
- [ ] `go vet ./...`
- [ ] `go test ./...`
- [ ] `go test -race ./...` (if relevant)
- [ ] `cd web && npm run typecheck && npm run lint && npm test && npm run build` (if web changed)

What you could not verify, and why:

## Docs

- [ ] `docs/API.md` / `README.md` updated if behaviour or flags changed
- [ ] `CHANGELOG.md` updated for user-visible changes
