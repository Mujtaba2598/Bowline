// Package storage implements Bowline's persistence layer.
//
// The initial backend is SQLite in WAL mode. All writes run on a single
// connection and inside a transaction. Readers use a separate read-only
// connection pool, so WAL lets them read while a write is in progress.
//
// Every write takes the next global revision number. A resource's
// resourceVersion is the revision that last modified it. Updates require the
// caller to pass the resourceVersion it read, which gives optimistic
// concurrency. Every write also appends a row to the change log so watch
// streams can read changes by revision.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

var (
	// ErrNotFound is returned when a resource does not exist.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyExists is returned when a resource with the same key exists.
	ErrAlreadyExists = errors.New("already exists")
	// ErrConflict is returned when an update has a stale resourceVersion.
	ErrConflict = errors.New("resource version conflict")
)

// Store is the SQLite-backed persistence layer.
type Store struct {
	path    string
	wdb     *sql.DB
	rdb     *sql.DB
	writeMu sync.Mutex
	notify  chan struct{}
	now     func() time.Time
}

const schemaVersion = 1

const schemaSQL = `
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS objects (
	kind TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	uid TEXT NOT NULL,
	resource_version INTEGER NOT NULL,
	generation INTEGER NOT NULL DEFAULT 1,
	labels TEXT NOT NULL DEFAULT '{}',
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (kind, namespace, name)
);
CREATE INDEX IF NOT EXISTS idx_objects_kind ON objects(kind, namespace);
CREATE TABLE IF NOT EXISTS changes (
	rev INTEGER PRIMARY KEY,
	type TEXT NOT NULL,
	kind TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	object TEXT NOT NULL DEFAULT '',
	ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_changes_kind ON changes(kind, rev);
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	type TEXT NOT NULL,
	reason TEXT NOT NULL,
	message TEXT NOT NULL,
	severity TEXT NOT NULL,
	source TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	labels TEXT NOT NULL DEFAULT '{}',
	ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts);
CREATE INDEX IF NOT EXISTS idx_events_resource ON events(kind, namespace, name, ts);
CREATE TABLE IF NOT EXISTS audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	actor TEXT NOT NULL,
	actor_type TEXT NOT NULL,
	verb TEXT NOT NULL,
	resource TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL,
	status_code INTEGER NOT NULL,
	ip TEXT NOT NULL DEFAULT '',
	request_id TEXT NOT NULL DEFAULT '',
	trace_id TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit(ts);
CREATE TABLE IF NOT EXISTS logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	allocation TEXT NOT NULL,
	workload TEXT NOT NULL DEFAULT '',
	namespace TEXT NOT NULL DEFAULT '',
	node TEXT NOT NULL DEFAULT '',
	stream TEXT NOT NULL,
	message TEXT NOT NULL,
	ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_logs_allocation ON logs(allocation, id);
CREATE INDEX IF NOT EXISTS idx_logs_workload ON logs(namespace, workload, id);
CREATE TABLE IF NOT EXISTS samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	cpu_used_milli INTEGER NOT NULL DEFAULT 0,
	memory_used_bytes INTEGER NOT NULL DEFAULT 0,
	cpu_percent REAL NOT NULL DEFAULT 0,
	memory_percent REAL NOT NULL DEFAULT 0,
	cpu_request_milli INTEGER NOT NULL DEFAULT 0,
	memory_request_bytes INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_samples_key ON samples(kind, name, ts);
CREATE TABLE IF NOT EXISTS node_credentials (
	node TEXT PRIMARY KEY,
	hash TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at INTEGER NOT NULL
);
`

// Open opens or creates the database at path.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("storage: empty path")
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("storage: create data directory: %w", err)
		}
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	wdb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open writer: %w", err)
	}
	wdb.SetMaxOpenConns(1)
	wdb.SetMaxIdleConns(1)

	rdb, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(10000)&_pragma=query_only(1)")
	if err != nil {
		_ = wdb.Close()
		return nil, fmt.Errorf("storage: open reader: %w", err)
	}
	rdb.SetMaxOpenConns(8)
	rdb.SetMaxIdleConns(8)

	s := &Store{path: path, wdb: wdb, rdb: rdb, notify: make(chan struct{}, 1), now: time.Now}
	if err := s.migrate(context.Background()); err != nil {
		_ = wdb.Close()
		_ = rdb.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("storage: begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("storage: apply schema: %w", err)
	}
	var current int
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current)
	if err != nil {
		return fmt.Errorf("storage: read schema version: %w", err)
	}
	if current < schemaVersion {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`, schemaVersion, s.now().UnixNano()); err != nil {
			return fmt.Errorf("storage: record migration: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO meta(key, value) VALUES('revision', '0')`); err != nil {
		return fmt.Errorf("storage: init revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("storage: commit migration: %w", err)
	}
	return nil
}

// Close closes the database handles.
func (s *Store) Close() error {
	var first error
	if err := s.wdb.Close(); err != nil && first == nil {
		first = err
	}
	if err := s.rdb.Close(); err != nil && first == nil {
		first = err
	}
	return first
}

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// Notify returns a channel that receives a signal after each committed write.
// Signals are coalesced; receivers should re-read state after each signal.
func (s *Store) Notify() <-chan struct{} { return s.notify }

func (s *Store) signal() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *Store) nextRevision(ctx context.Context, tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx,
		`UPDATE meta SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT) WHERE key = 'revision' RETURNING CAST(value AS INTEGER)`,
	).Scan(&rev)
	if err != nil {
		return 0, fmt.Errorf("storage: increment revision: %w", err)
	}
	return rev, nil
}

// GetMeta reads a metadata value.
func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.rdb.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetMeta writes a metadata value.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.wdb.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return err
	}
	s.signal()
	return nil
}

// Revision returns the current global revision.
func (s *Store) Revision(ctx context.Context) (int64, error) {
	var rev int64
	err := s.rdb.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM meta WHERE key = 'revision'`).Scan(&rev)
	if err != nil {
		return 0, err
	}
	return rev, nil
}

const isoLayout = time.RFC3339Nano

func encodeTime(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func decodeTime(ns int64) time.Time {
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns).UTC()
}

// ensure the layout constant is used so the compiler keeps it for future
// text encodings.
var _ = isoLayout

// --- Generic resources ---

// ListOptions filters a List call.
type ListOptions struct {
	LabelSelector map[string]string
}

// ResourceAccessor gives typed access to one resource kind.
type ResourceAccessor[T v1.Resource] struct {
	kind  string
	newFn func() T
}

// NewAccessor creates a typed accessor for a resource kind.
func NewAccessor[T v1.Resource](kind string, newFn func() T) *ResourceAccessor[T] {
	return &ResourceAccessor[T]{kind: kind, newFn: newFn}
}

// Kind returns the resource kind name.
func (a *ResourceAccessor[T]) Kind() string { return a.kind }

// Get reads one resource.
func (a *ResourceAccessor[T]) Get(ctx context.Context, s *Store, ns, name string) (T, error) {
	var zero T
	row := s.rdb.QueryRowContext(ctx, `SELECT data FROM objects WHERE kind = ? AND namespace = ? AND name = ?`, a.kind, ns, name)
	var data string
	if err := row.Scan(&data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return zero, ErrNotFound
		}
		return zero, err
	}
	obj := a.newFn()
	if err := json.Unmarshal([]byte(data), obj); err != nil {
		return zero, fmt.Errorf("storage: decode %s %s/%s: %w", a.kind, ns, name, err)
	}
	return obj, nil
}

// List returns all resources of this kind in namespace ns. An empty ns lists
// every namespace.
func (a *ResourceAccessor[T]) List(ctx context.Context, s *Store, ns string, opts ...ListOptions) ([]T, error) {
	var rows *sql.Rows
	var err error
	if ns == "" {
		rows, err = s.rdb.QueryContext(ctx, `SELECT data FROM objects WHERE kind = ? ORDER BY name`, a.kind)
	} else {
		rows, err = s.rdb.QueryContext(ctx, `SELECT data FROM objects WHERE kind = ? AND namespace = ? ORDER BY name`, a.kind, ns)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	var selector map[string]string
	if len(opts) > 0 {
		selector = opts[0].LabelSelector
	}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		obj := a.newFn()
		if err := json.Unmarshal([]byte(data), obj); err != nil {
			return nil, fmt.Errorf("storage: decode %s: %w", a.kind, err)
		}
		if !matchLabels(obj.GetMeta().Labels, selector) {
			continue
		}
		out = append(out, obj)
	}
	return out, rows.Err()
}

func matchLabels(labels, selector map[string]string) bool {
	for k, v := range selector {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func (a *ResourceAccessor[T]) namespaceOf(obj T) string {
	ns := obj.GetMeta().Namespace
	if ns == "" && a.kind != v1.KindCluster && a.kind != v1.KindNode && a.kind != v1.KindRole && a.kind != v1.KindUser && a.kind != v1.KindRoleBinding {
		ns = v1.DefaultNamespace
		obj.GetMeta().Namespace = ns
	}
	return ns
}

// Create stores a new resource. It fills UID, resourceVersion, generation and
// timestamps in the object metadata.
func (a *ResourceAccessor[T]) Create(ctx context.Context, s *Store, obj T) error {
	meta := obj.GetMeta()
	if meta.Name == "" {
		return errors.New("storage: resource name is required")
	}
	ns := a.namespaceOf(obj)
	now := s.now().UTC()
	meta.CreatedAt = now
	meta.UpdatedAt = now
	meta.ResourceVersion = 0
	meta.Generation = 1
	meta.UID = NewUID()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM objects WHERE kind = ? AND namespace = ? AND name = ?`, a.kind, ns, meta.Name).Scan(&exists)
	if err == nil {
		return ErrAlreadyExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	rev, err := s.nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	meta.ResourceVersion = rev
	data, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	labels, _ := json.Marshal(meta.Labels)
	_, err = tx.ExecContext(ctx,
		`INSERT INTO objects(kind, namespace, name, uid, resource_version, generation, labels, data, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		a.kind, ns, meta.Name, meta.UID, meta.ResourceVersion, meta.Generation, string(labels), string(data), encodeTime(now), encodeTime(now))
	if err != nil {
		return fmt.Errorf("storage: insert %s %s/%s: %w", a.kind, ns, meta.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO changes(rev, type, kind, namespace, name, object, ts) VALUES(?,?,?,?,?,?,?)`,
		rev, "ADDED", a.kind, ns, meta.Name, string(data), encodeTime(now)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.signal()
	return nil
}

func specOf(data []byte) string {
	var probe struct {
		Spec json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || len(probe.Spec) == 0 {
		return ""
	}
	return string(probe.Spec)
}

// Update saves obj if its resourceVersion matches the stored version. On
// success it sets the new resourceVersion, updatedAt and, when the spec
// changed, increments generation.
func (a *ResourceAccessor[T]) Update(ctx context.Context, s *Store, obj T) error {
	meta := obj.GetMeta()
	if meta.Name == "" {
		return errors.New("storage: resource name is required")
	}
	if meta.ResourceVersion == 0 {
		return errors.New("storage: update requires resourceVersion")
	}
	ns := meta.Namespace
	if ns == "" && a.kind != v1.KindCluster && a.kind != v1.KindNode && a.kind != v1.KindRole && a.kind != v1.KindUser && a.kind != v1.KindRoleBinding {
		ns = v1.DefaultNamespace
		meta.Namespace = ns
	}
	now := s.now().UTC()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var curRV int64
	var curGen int64
	var curData string
	err = tx.QueryRowContext(ctx, `SELECT resource_version, generation, data FROM objects WHERE kind = ? AND namespace = ? AND name = ?`, a.kind, ns, meta.Name).Scan(&curRV, &curGen, &curData)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if curRV != meta.ResourceVersion {
		return fmt.Errorf("%w: %s %s/%s is at version %d, update was based on %d", ErrConflict, a.kind, ns, meta.Name, curRV, meta.ResourceVersion)
	}
	rev, err := s.nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	gen := curGen
	if specOf([]byte(curData)) != specOf(mustJSON(obj)) {
		gen++
	}
	meta.ResourceVersion = rev
	meta.Generation = gen
	meta.UpdatedAt = now
	data, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	labels, _ := json.Marshal(meta.Labels)
	res, err := tx.ExecContext(ctx,
		`UPDATE objects SET uid = ?, resource_version = ?, generation = ?, labels = ?, data = ?, updated_at = ? WHERE kind = ? AND namespace = ? AND name = ? AND resource_version = ?`,
		meta.UID, rev, gen, string(labels), string(data), encodeTime(now), a.kind, ns, meta.Name, curRV)
	if err != nil {
		return fmt.Errorf("storage: update %s %s/%s: %w", a.kind, ns, meta.Name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO changes(rev, type, kind, namespace, name, object, ts) VALUES(?,?,?,?,?,?,?)`,
		rev, "MODIFIED", a.kind, ns, meta.Name, string(data), encodeTime(now)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.signal()
	return nil
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// Delete removes a resource. It returns the deleted object as it was before
// the deletion.
func (a *ResourceAccessor[T]) Delete(ctx context.Context, s *Store, ns, name string) (T, error) {
	var zero T
	if ns == "" && a.kind != v1.KindCluster && a.kind != v1.KindNode && a.kind != v1.KindRole && a.kind != v1.KindUser && a.kind != v1.KindRoleBinding {
		ns = v1.DefaultNamespace
	}
	now := s.now().UTC()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer func() { _ = tx.Rollback() }()

	var data string
	err = tx.QueryRowContext(ctx, `SELECT data FROM objects WHERE kind = ? AND namespace = ? AND name = ?`, a.kind, ns, name).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, ErrNotFound
	}
	if err != nil {
		return zero, err
	}
	prev := a.newFn()
	if err := json.Unmarshal([]byte(data), prev); err != nil {
		return zero, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM objects WHERE kind = ? AND namespace = ? AND name = ?`, a.kind, ns, name); err != nil {
		return zero, err
	}
	rev, err := s.nextRevision(ctx, tx)
	if err != nil {
		return zero, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO changes(rev, type, kind, namespace, name, object, ts) VALUES(?,?,?,?,?,?,?)`,
		rev, "DELETED", a.kind, ns, name, data, encodeTime(now)); err != nil {
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, err
	}
	s.signal()
	return prev, nil
}

// --- Change log ---

// ChangesSince returns change records with revision > since in revision order.
func (s *Store) ChangesSince(ctx context.Context, since int64, limit int) ([]v1.Change, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT rev, type, kind, namespace, name, object, ts FROM changes WHERE rev > ? ORDER BY rev LIMIT ?`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []v1.Change
	for rows.Next() {
		var c v1.Change
		var ts int64
		if err := rows.Scan(&c.Revision, &c.Type, &c.Kind, &c.Namespace, &c.Name, &c.Object, &ts); err != nil {
			return nil, err
		}
		c.Timestamp = decodeTime(ts)
		if c.Kind == v1.KindEvent && c.Object != "" {
			var ev v1.Event
			if err := json.Unmarshal([]byte(c.Object), &ev); err == nil {
				c.Event = &ev
				c.Object = ""
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// OldestChangeRev returns the lowest revision still stored in the change log.
func (s *Store) OldestChangeRev(ctx context.Context) (int64, bool, error) {
	var rev sql.NullInt64
	if err := s.rdb.QueryRowContext(ctx, `SELECT MIN(rev) FROM changes`).Scan(&rev); err != nil {
		return 0, false, err
	}
	if !rev.Valid {
		return 0, false, nil
	}
	return rev.Int64, true, nil
}

// PruneChanges deletes change records with revision below beforeRev.
func (s *Store) PruneChanges(ctx context.Context, beforeRev int64) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.wdb.ExecContext(ctx, `DELETE FROM changes WHERE rev < ?`, beforeRev)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Events ---

// AppendEvent stores an event and publishes it on the change stream.
func (s *Store) AppendEvent(ctx context.Context, ev *v1.Event) error {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = s.now().UTC()
	}
	labels, _ := json.Marshal(ev.Labels)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO events(type, reason, message, severity, source, actor, kind, namespace, name, labels, ts) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		ev.Type, ev.Reason, ev.Message, ev.Severity, ev.Source, ev.Actor, ev.Kind, ev.Namespace, ev.Name, string(labels), encodeTime(ev.Timestamp))
	if err != nil {
		return fmt.Errorf("storage: insert event: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil {
		ev.ID = id
	}
	rev, err := s.nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(ev)
	if _, err := tx.ExecContext(ctx, `INSERT INTO changes(rev, type, kind, namespace, name, object, ts) VALUES(?,?,?,?,?,?,?)`,
		rev, "ADDED", v1.KindEvent, ev.Namespace, ev.Name, string(data), encodeTime(ev.Timestamp)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.signal()
	return nil
}

// EventFilter filters ListEvents.
type EventFilter struct {
	Kind      string
	Namespace string
	Name      string
	Severity  string
	Since     time.Time
	Limit     int
}

// ListEvents returns events, newest first.
func (s *Store) ListEvents(ctx context.Context, f EventFilter) ([]v1.Event, error) {
	limit := f.Limit
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	q := strings.Builder{}
	q.WriteString(`SELECT id, type, reason, message, severity, source, actor, kind, namespace, name, labels, ts FROM events WHERE 1=1`)
	args := []any{}
	if f.Kind != "" {
		q.WriteString(` AND kind = ?`)
		args = append(args, f.Kind)
	}
	if f.Namespace != "" {
		q.WriteString(` AND namespace = ?`)
		args = append(args, f.Namespace)
	}
	if f.Name != "" {
		q.WriteString(` AND name = ?`)
		args = append(args, f.Name)
	}
	if f.Severity != "" {
		q.WriteString(` AND severity = ?`)
		args = append(args, f.Severity)
	}
	if !f.Since.IsZero() {
		q.WriteString(` AND ts > ?`)
		args = append(args, encodeTime(f.Since))
	}
	q.WriteString(` ORDER BY id DESC LIMIT ?`)
	args = append(args, limit)
	rows, err := s.rdb.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []v1.Event{}
	for rows.Next() {
		var ev v1.Event
		var labels string
		var ts int64
		if err := rows.Scan(&ev.ID, &ev.Type, &ev.Reason, &ev.Message, &ev.Severity, &ev.Source, &ev.Actor, &ev.Kind, &ev.Namespace, &ev.Name, &labels, &ts); err != nil {
			return nil, err
		}
		ev.Timestamp = decodeTime(ts)
		if labels != "" {
			_ = json.Unmarshal([]byte(labels), &ev.Labels)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// EventsSinceID returns events with id > afterID, oldest first.
func (s *Store) EventsSinceID(ctx context.Context, afterID int64, limit int) ([]v1.Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT id, type, reason, message, severity, source, actor, kind, namespace, name, labels, ts FROM events WHERE id > ? ORDER BY id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []v1.Event{}
	for rows.Next() {
		var ev v1.Event
		var labels string
		var ts int64
		if err := rows.Scan(&ev.ID, &ev.Type, &ev.Reason, &ev.Message, &ev.Severity, &ev.Source, &ev.Actor, &ev.Kind, &ev.Namespace, &ev.Name, &labels, &ts); err != nil {
			return nil, err
		}
		ev.Timestamp = decodeTime(ts)
		_ = json.Unmarshal([]byte(labels), &ev.Labels)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// PruneEvents removes events older than the given time.
func (s *Store) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.wdb.ExecContext(ctx, `DELETE FROM events WHERE ts < ?`, encodeTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Audit ---

// AppendAudit stores an audit record.
func (s *Store) AppendAudit(ctx context.Context, a *v1.AuditRecord) error {
	if a.Time.IsZero() {
		a.Time = s.now().UTC()
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.wdb.ExecContext(ctx,
		`INSERT INTO audit(ts, actor, actor_type, verb, resource, namespace, name, result, status_code, ip, request_id, trace_id, message) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		encodeTime(a.Time), a.Actor, a.ActorType, a.Verb, a.Resource, a.Namespace, a.Name, a.Result, a.StatusCode, a.IP, a.RequestID, a.TraceID, a.Message)
	if err != nil {
		return fmt.Errorf("storage: insert audit: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil {
		a.ID = id
	}
	s.signal()
	return nil
}

// AuditFilter filters ListAudit.
type AuditFilter struct {
	Actor    string
	Resource string
	Verb     string
	Since    time.Time
	Limit    int
}

// ListAudit returns audit records, newest first.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]v1.AuditRecord, error) {
	limit := f.Limit
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	q := strings.Builder{}
	q.WriteString(`SELECT id, ts, actor, actor_type, verb, resource, namespace, name, result, status_code, ip, request_id, trace_id, message FROM audit WHERE 1=1`)
	args := []any{}
	if f.Actor != "" {
		q.WriteString(` AND actor = ?`)
		args = append(args, f.Actor)
	}
	if f.Resource != "" {
		q.WriteString(` AND resource = ?`)
		args = append(args, f.Resource)
	}
	if f.Verb != "" {
		q.WriteString(` AND verb = ?`)
		args = append(args, f.Verb)
	}
	if !f.Since.IsZero() {
		q.WriteString(` AND ts > ?`)
		args = append(args, encodeTime(f.Since))
	}
	q.WriteString(` ORDER BY id DESC LIMIT ?`)
	args = append(args, limit)
	rows, err := s.rdb.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []v1.AuditRecord{}
	for rows.Next() {
		var a v1.AuditRecord
		var ts int64
		if err := rows.Scan(&a.ID, &ts, &a.Actor, &a.ActorType, &a.Verb, &a.Resource, &a.Namespace, &a.Name, &a.Result, &a.StatusCode, &a.IP, &a.RequestID, &a.TraceID, &a.Message); err != nil {
			return nil, err
		}
		a.Time = decodeTime(ts)
		out = append(out, a)
	}
	return out, rows.Err()
}

// --- Logs ---

// AppendLogs stores a batch of log lines.
func (s *Store) AppendLogs(ctx context.Context, lines []v1.LogLine) error {
	if len(lines) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO logs(allocation, workload, namespace, node, stream, message, ts) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, l := range lines {
		if l.Timestamp.IsZero() {
			l.Timestamp = s.now().UTC()
		}
		if _, err := stmt.ExecContext(ctx, l.Allocation, l.Workload, l.Namespace, l.Node, l.Stream, l.Message, encodeTime(l.Timestamp)); err != nil {
			return err
		}
	}
	// Logs are not resources, but they wake watchers.
	if err := tx.Commit(); err != nil {
		return err
	}
	s.signal()
	return nil
}

// LogFilter filters GetLogs.
type LogFilter struct {
	Allocation string
	Workload   string
	Namespace  string
	Node       string
	Tail       int
	AfterID    int64
	Limit      int
	Since      time.Time
}

// GetLogs returns log lines in ascending order of id.
func (s *Store) GetLogs(ctx context.Context, f LogFilter) ([]v1.LogLine, error) {
	limit := f.Limit
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	q := strings.Builder{}
	q.WriteString(`SELECT id, allocation, workload, namespace, node, stream, message, ts FROM logs WHERE 1=1`)
	args := []any{}
	if f.Allocation != "" {
		q.WriteString(` AND allocation = ?`)
		args = append(args, f.Allocation)
	}
	if f.Workload != "" {
		q.WriteString(` AND workload = ? AND namespace = ?`)
		args = append(args, f.Workload, f.Namespace)
	}
	if f.Node != "" {
		q.WriteString(` AND node = ?`)
		args = append(args, f.Node)
	}
	if f.AfterID > 0 {
		q.WriteString(` AND id > ?`)
		args = append(args, f.AfterID)
	}
	if !f.Since.IsZero() {
		q.WriteString(` AND ts > ?`)
		args = append(args, encodeTime(f.Since))
	}
	if f.Tail > 0 {
		// Fetch the newest N lines, then return them oldest-first.
		q.WriteString(` ORDER BY id DESC LIMIT ?`)
		args = append(args, f.Tail)
	} else {
		q.WriteString(` ORDER BY id ASC LIMIT ?`)
		args = append(args, limit)
	}
	rows, err := s.rdb.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []v1.LogLine{}
	for rows.Next() {
		var l v1.LogLine
		var ts int64
		if err := rows.Scan(&l.ID, &l.Allocation, &l.Workload, &l.Namespace, &l.Node, &l.Stream, &l.Message, &ts); err != nil {
			return nil, err
		}
		l.Timestamp = decodeTime(ts)
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.Tail > 0 {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// PruneLogs keeps at most maxLines lines per allocation and deletes lines older
// than before only when the allocation has more than maxLines. It returns the
// number of deleted lines.
func (s *Store) PruneLogs(ctx context.Context, maxLines int, before time.Time) (int64, error) {
	if maxLines <= 0 {
		maxLines = 5000
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Keep lines newer than before, or the newest maxLines per allocation.
	res, err := s.wdb.ExecContext(ctx, `
DELETE FROM logs WHERE id IN (
  SELECT id FROM (
    SELECT id, allocation, ts, ROW_NUMBER() OVER (PARTITION BY allocation ORDER BY id DESC) AS rn FROM logs
  ) WHERE rn > ? AND ts < ?
)`, maxLines, encodeTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PruneLogsBefore deletes log lines older than before regardless of count.
func (s *Store) PruneLogsBefore(ctx context.Context, before time.Time) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.wdb.ExecContext(ctx, `DELETE FROM logs WHERE ts < ?`, encodeTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Metric samples ---

// AppendSamples stores metric samples.
func (s *Store) AppendSamples(ctx context.Context, samples []v1.MetricSample) error {
	if len(samples) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.wdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO samples(ts, kind, name, namespace, cpu_used_milli, memory_used_bytes, cpu_percent, memory_percent, cpu_request_milli, memory_request_bytes) VALUES(?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, m := range samples {
		if m.Timestamp.IsZero() {
			m.Timestamp = s.now().UTC()
		}
		if _, err := stmt.ExecContext(ctx, encodeTime(m.Timestamp), m.Kind, m.Name, m.Namespace, m.CPUUsedMilli, m.MemoryUsedBytes, m.CPUPercent, m.MemoryPercent, m.CPURequestMilli, m.MemoryRequestBytes); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.signal()
	return nil
}

// SampleFilter filters ListSamples.
type SampleFilter struct {
	Kind      string
	Name      string
	Namespace string
	Since     time.Time
	Limit     int
}

// ListSamples returns metric samples in ascending time order.
func (s *Store) ListSamples(ctx context.Context, f SampleFilter) ([]v1.MetricSample, error) {
	limit := f.Limit
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	q := strings.Builder{}
	q.WriteString(`SELECT id, ts, kind, name, namespace, cpu_used_milli, memory_used_bytes, cpu_percent, memory_percent, cpu_request_milli, memory_request_bytes FROM samples WHERE 1=1`)
	args := []any{}
	if f.Kind != "" {
		q.WriteString(` AND kind = ?`)
		args = append(args, f.Kind)
	}
	if f.Name != "" {
		q.WriteString(` AND name = ?`)
		args = append(args, f.Name)
	}
	if f.Namespace != "" {
		q.WriteString(` AND namespace = ?`)
		args = append(args, f.Namespace)
	}
	if !f.Since.IsZero() {
		q.WriteString(` AND ts > ?`)
		args = append(args, encodeTime(f.Since))
	}
	q.WriteString(` ORDER BY id DESC LIMIT ?`)
	args = append(args, limit)
	rows, err := s.rdb.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []v1.MetricSample{}
	for rows.Next() {
		var m v1.MetricSample
		var ts int64
		if err := rows.Scan(&m.ID, &ts, &m.Kind, &m.Name, &m.Namespace, &m.CPUUsedMilli, &m.MemoryUsedBytes, &m.CPUPercent, &m.MemoryPercent, &m.CPURequestMilli, &m.MemoryRequestBytes); err != nil {
			return nil, err
		}
		m.Timestamp = decodeTime(ts)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// PruneSamples removes samples older than before.
func (s *Store) PruneSamples(ctx context.Context, before time.Time) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.wdb.ExecContext(ctx, `DELETE FROM samples WHERE ts < ?`, encodeTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Node credentials ---

// PutNodeCredential stores the hash of a node's agent credential.
func (s *Store) PutNodeCredential(ctx context.Context, node, hash string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.wdb.ExecContext(ctx,
		`INSERT INTO node_credentials(node, hash, created_at, last_used_at) VALUES(?,?,?,0) ON CONFLICT(node) DO UPDATE SET hash = excluded.hash, created_at = excluded.created_at, last_used_at = 0`,
		node, hash, s.now().UTC().UnixNano())
	return err
}

// VerifyNodeCredential checks a credential hash for a node and records use.
func (s *Store) VerifyNodeCredential(ctx context.Context, node, hash string) (bool, error) {
	var stored string
	err := s.rdb.QueryRowContext(ctx, `SELECT hash FROM node_credentials WHERE node = ?`, node).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stored != hash {
		return false, nil
	}
	s.writeMu.Lock()
	_, _ = s.wdb.ExecContext(ctx, `UPDATE node_credentials SET last_used_at = ? WHERE node = ?`, s.now().UTC().UnixNano(), node)
	s.writeMu.Unlock()
	return true, nil
}

// DeleteNodeCredential removes a node credential.
func (s *Store) DeleteNodeCredential(ctx context.Context, node string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.wdb.ExecContext(ctx, `DELETE FROM node_credentials WHERE node = ?`, node)
	return err
}

// Backup writes a consistent snapshot of the database to dest using SQLite
// VACUUM INTO. The destination file must not exist. Restoring requires
// stopping the control plane and replacing the database file with the backup.
func (s *Store) Backup(ctx context.Context, dest string) error {
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.wdb.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("storage: backup: %w", err)
	}
	return nil
}

// --- Stats ---

// Stats describes storage usage.
type Stats struct {
	Path          string         `json:"path"`
	Revision      int64          `json:"revision"`
	SchemaVersion int            `json:"schemaVersion"`
	ObjectsByKind map[string]int `json:"objectsByKind"`
	Events        int            `json:"events"`
	AuditRecords  int            `json:"auditRecords"`
	LogLines      int            `json:"logLines"`
	MetricSamples int            `json:"metricSamples"`
	Changes       int            `json:"changes"`
	FileSizeBytes int64          `json:"fileSizeBytes"`
	WalSizeBytes  int64          `json:"walSizeBytes"`
}

// Stats returns current storage statistics.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{Path: s.path, ObjectsByKind: map[string]int{}, SchemaVersion: schemaVersion}
	rev, err := s.Revision(ctx)
	if err != nil {
		return st, err
	}
	st.Revision = rev
	rows, err := s.rdb.QueryContext(ctx, `SELECT kind, COUNT(*) FROM objects GROUP BY kind`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			rows.Close()
			return st, err
		}
		st.ObjectsByKind[kind] = n
	}
	rows.Close()
	counts := []struct {
		table string
		dest  *int
	}{
		{"events", &st.Events},
		{"audit", &st.AuditRecords},
		{"logs", &st.LogLines},
		{"samples", &st.MetricSamples},
		{"changes", &st.Changes},
	}
	for _, c := range counts {
		if err := s.rdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+c.table).Scan(c.dest); err != nil {
			return st, err
		}
	}
	if fi, err := os.Stat(s.path); err == nil {
		st.FileSizeBytes = fi.Size()
	}
	if fi, err := os.Stat(s.path + "-wal"); err == nil {
		st.WalSizeBytes = fi.Size()
	}
	return st, nil
}
