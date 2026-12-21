# Developing Bowline

## Prerequisites

- Go 1.24+ (tested with 1.27.5)
- Node.js 20+ and npm (tested with 24 / 11)
- Linux or macOS for process-runtime testing; Windows can build and run the CLI, but integration tests that use `sh` and POSIX signals target Unix
- Optional: Docker daemon for manual docker-runtime testing

## Layout

See the repository layout in the [README](../README.md). In short: `api/v1` shared types; `cmd/*` entrypoints; `internal/*` server-side packages; `pkg/*` reusable libraries (runtime, scheduler, intelligence, sdk, validation); `web/` dashboard.

## Build and run

```bash
make build                 # Go binaries + web/dist
./scripts/dev.sh           # starts apiserver on :8080 and an agent, with data under ./.dev
```

`scripts/dev.sh` writes logs to `.dev/server.log` and `.dev/agent.log`, an admin password to `.dev/data/admin-password`, and a CLI config to `.dev/cli.json`. Stop with Ctrl+C; it stops the child processes using its pid files.

## Tests

```bash
make fmt                   # gofmt -l check
make vet                   # go vet ./...
make test                  # go test ./...
make test-race             # go test -race ./...
cd web && npm run typecheck && npm run lint && npm test && npm run build
```

Integration tests live in `internal/server/server_test.go` and `internal/server/lifecycle_test.go`. They start a real API server on a free loopback port with a temporary SQLite database, run a real in-process agent with the `process` runtime, and exercise the full lifecycle over HTTP using `pkg/sdk`. They take roughly 25 seconds (60 with `-race`). No Docker daemon is needed.

A manual end-to-end script is provided:

```bash
./scripts/e2e.sh           # builds binaries, starts server + agent on 127.0.0.1:18080, runs CLI checks
```

## Frontend

```bash
cd web
npm ci
npm run dev                # Vite dev server on :5173, proxies /api and /healthz to http://127.0.0.1:8080
npm test                   # vitest
npm run build              # outputs web/dist
```

The dev proxy target can be changed with `BOWLINE_API` (default `http://127.0.0.1:8080`).

## Code conventions

- Go: `gofmt`, `go vet` clean; no global state beyond package-level constants; errors returned with context (`fmt.Errorf("...: %w", err)`); HTTP errors use the `{"error":{code,message}}` envelope; handlers never log secrets.
- Timestamps in UTC. Durations in seconds/milliseconds fields are named explicitly (`cpuMilli`, `memoryBytes`, `intervalSeconds`).
- Controllers must be idempotent and must not depend on in-memory state for correctness.
- New API routes must be registered with `s.add`/`addPublicRoute`/agent wrappers so they appear in `/api/v1/openapi.json` and RBAC applies.
- Frontend: TypeScript strict; TanStack Query for server state; `useWatchStream` refresh pattern for live data; no new heavy dependencies without discussion.
- Tests must use real logic, not mocks of the code under test. Do not weaken assertions to make a failure pass; fix the cause.

## Making a change

1. Create a branch.
2. Add or update tests that fail without the change.
3. Run `make fmt vet test` and the web checks.
4. Update docs (`docs/API.md`, `README.md`) when behaviour or flags change.
5. Open a pull request describing the problem, the change, and what you ran.

## Debugging

- `bowline-apiserver --log-level debug --log-format text`
- `bowlinectl -o json get allocations` for raw fields; `bowlinectl describe allocation <ns>/<name>`
- `bowlinectl diagnostics` and the System page (dashboard) show subsystem and controller health with last errors.
- Agent state files: `<agent-data-dir>/state/<namespace>/<allocation>.json`; logs of a process workload are under the allocation's log file path shown in `bowlinectl describe allocation`.

## Releasing

1. Update `pkg/version/version.go` and `CHANGELOG.md`.
2. Tag `vX.Y.Z`. The release workflow builds cross-platform archives with `web/dist` and attaches checksums.
