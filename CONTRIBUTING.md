# Contributing to Bowline

Thanks for your interest. Bowline values small, verifiable changes and honest documentation.

## Ways to contribute

- Report bugs with reproduction steps, version/commit, expected and actual behaviour.
- Improve docs, examples and troubleshooting entries.
- Add tests for uncovered behaviour (see `docs/BUILD_STATUS.md` for gaps).
- Implement roadmap items (`docs/ROADMAP.md`) after opening an issue to agree on the approach.

## Ground rules

- Be respectful; follow the [Code of Conduct](CODE_OF_CONDUCT.md).
- Never present unverified behaviour as working. If something is tested only by unit tests or cannot be tested in your environment, say so in the PR.
- Do not add fake data, mocked "success" paths, or placeholder metrics to user-facing surfaces.
- Security issues: report privately as described in [SECURITY.md](SECURITY.md), not in a public issue.

## Development workflow

1. Fork the repository and create a branch.
2. Set up: Go 1.24+, Node 20+ (for `web/`), optional Docker.
3. Make your change with tests.
4. Run the checks:

```bash
gofmt -l cmd internal pkg api
go vet ./...
go test ./...
go test -race ./...
cd web && npm run typecheck && npm run lint && npm test && npm run build
```

5. Update docs if behaviour, flags, API shapes or limitations change.
6. Open a pull request using the template. Describe what you ran and what you could not verify.

## Commit and PR style

- Small commits with a clear subject ("scheduler: reject GPU requests when node has none").
- One logical change per PR; include migration or API notes if relevant.
- Add a `CHANGELOG.md` entry under "Unreleased" for user-visible changes.

## Code review expectations

- Correctness first: controller changes must be idempotent and must not rely on in-memory state.
- Tests must exercise real logic. Do not weaken assertions to make a failure go away; fix the cause or document why the test was wrong.
- Security-sensitive changes (auth, RBAC, secrets, agent credentials, automation execution) need tests for the denial paths too.
- Public API changes require `docs/API.md` updates and route registration through the `s.add` helpers.

## Adding a new resource or endpoint

1. Add types/constants in `api/v1`.
2. Add a typed accessor in `internal/storage/accessors.go` if it is a stored resource.
3. Register routes with `s.add`/`s.addPublicRoute` (so RBAC and `/api/v1/openapi.json` include them).
4. Add SDK methods in `pkg/sdk/client.go` if it is user-facing.
5. Add CLI commands if it is a common operator action.
6. Add tests in `internal/server` and, where relevant, `web`.

## License

By contributing you agree that your contributions are licensed under the MIT License (see `LICENSE`).
