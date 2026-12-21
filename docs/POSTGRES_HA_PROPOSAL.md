# PostgreSQL and High Availability — Architecture Proposal

Status: proposal only. No code changes made. SQLite compatibility must remain.

## Existing SQLite design

- `internal/storage` exposes a `Store` backed by SQLite.
- Resources are stored as rows with versioning and a change log.
- `internal/eventbus` appends events via `store.AppendEvent`.
- Server uses a single database file; backup copies the file.
- No connection pooling; one process owns the file.

## PostgreSQL compatibility requirements

- Replace SQLite-specific SQL and pragmas with portable SQL.
- Use a driver that supports PostgreSQL (e.g. pgx) behind the same Store interface.
- Keep the Store interface unchanged so callers do not change.
- Support connection strings via environment variable.
- Handle UUID/JSONB types or keep TEXT JSON.

## Transaction differences

- SQLite uses file-level locking; PostgreSQL uses MVCC.
- Need explicit transactions for multi-row updates (workload + allocation + status).
- Conflict handling via version columns (optimistic concurrency) instead of SQLite busy errors.

## Concurrency implications

- Multiple control-plane instances can share PostgreSQL.
- Need idempotent writes and upserts.
- Watch streams and change log need ordering guarantees (monotonic IDs).

## Migration strategy

- Add a migration runner (golang-migrate or goose) with numbered SQL files.
- Maintain SQLite migrations for backward compat.
- Provide a data export/import tool from SQLite to PostgreSQL.

## Connection pooling

- Use pgxpool with min/max connections.
- Configure timeouts and health checks.
- Expose pool metrics.

## Recovery and backup

- PostgreSQL backups via pg_dump or continuous archiving.
- Restore procedure documented.
- Point-in-time recovery optional.

## Multi-instance coordination

- Leader election via PostgreSQL advisory locks or a separate lock table.
- Only the leader runs automation and GC controllers.
- Followers serve reads and proxy writes.

## Existing files that would need modification

- `internal/storage/*.go` — SQL dialect, transactions, pooling.
- `internal/storage/store.go` — Store construction and driver selection.
- `cmd/bowline-apiserver/main.go` — flags/env for database URL.
- `internal/server/*.go` — backup endpoint (file copy vs pg_dump).
- `docs/BUILD_STATUS.md` — document backend.
- `.github/workflows/ci.yml` — PostgreSQL service container.
- `deploy/Dockerfile` and compose files — database dependency.

No changes applied in this phase.