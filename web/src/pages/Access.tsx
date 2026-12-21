import { useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, type AuditRecord, type Role, type RoleBinding, type UserView } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, Field, Modal, PageHeader, PhaseBadge, Spinner, Tabs, useToast } from '../components/ui';
import { fmtDateTime, timeAgo } from '../format';

export default function Access() {
  const toast = useToast();
  const qc = useQueryClient();
  const [tab, setTab] = useState('users');
  const users = useApi<{ items: UserView[] }>(['access', 'users'], tab === 'users' ? '/api/v1/access/users' : null, 15000);
  const roles = useApi<{ items: Role[] }>(['access', 'roles'], tab === 'roles' ? '/api/v1/access/roles' : null, 30000);
  const bindings = useApi<{ items: RoleBinding[] }>(['access', 'rolebindings'], tab === 'rolebindings' ? '/api/v1/access/rolebindings' : null, 15000);
  const roleNames = useApi<{ items: Role[] }>(['access', 'roles', 'for-bind'], '/api/v1/access/roles', 30000);

  // Users
  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState({ name: '', displayName: '', password: '', role: 'viewer' });
  const [busy, setBusy] = useState(false);
  const [deletingUser, setDeletingUser] = useState<UserView | null>(null);

  // Bindings
  const [bindOpen, setBindOpen] = useState(false);
  const [bindForm, setBindForm] = useState({ name: '', user: '', role: 'operator' });
  const [deletingBinding, setDeletingBinding] = useState<RoleBinding | null>(null);

  // Audit
  const [auditFilter, setAuditFilter] = useState({ actor: '', resource: '', verb: '', limit: '100' });
  const auditQuery = useMemo(() => {
    const p = new URLSearchParams();
    if (auditFilter.actor.trim()) p.set('actor', auditFilter.actor.trim());
    if (auditFilter.resource.trim()) p.set('resource', auditFilter.resource.trim());
    if (auditFilter.verb.trim()) p.set('verb', auditFilter.verb.trim());
    p.set('limit', auditFilter.limit);
    return p.toString();
  }, [auditFilter]);
  const audit = useApi<{ items: AuditRecord[] }>(['access', 'audit', auditQuery], tab === 'audit' ? `/api/v1/access/audit?${auditQuery}` : null, 8000);

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['access', 'users'] });
    void qc.invalidateQueries({ queryKey: ['access', 'rolebindings'] });
    void qc.invalidateQueries({ queryKey: ['access', 'audit'] });
  };

  const createUser = async () => {
    if (!/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(form.name.trim())) {
      toast.err(new Error('Username must contain lowercase letters, digits and dashes only.'));
      return;
    }
    if (form.password.length < 8) {
      toast.err(new Error('Password must be at least 8 characters.'));
      return;
    }
    setBusy(true);
    try {
      await api('/api/v1/access/users', { method: 'POST', body: { name: form.name.trim(), displayName: form.displayName.trim(), password: form.password, role: form.role === 'none' ? '' : form.role } });
      toast.ok(`User ${form.name.trim()} created${form.role !== 'none' ? ` with role ${form.role}` : ''}`);
      setCreateOpen(false);
      setForm({ name: '', displayName: '', password: '', role: 'viewer' });
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const toggleDisabled = async (u: UserView) => {
    try {
      const next = !u.spec.disabled;
      await api(`/api/v1/access/users/${encodeURIComponent(u.metadata.name)}`, { method: 'PUT', body: { disabled: next } });
      toast.ok(`User ${u.metadata.name} ${next ? 'disabled' : 'enabled'}`);
      refresh();
    } catch (err) {
      toast.err(err);
    }
  };

  const removeUser = async () => {
    if (!deletingUser) return;
    setBusy(true);
    try {
      await api(`/api/v1/access/users/${encodeURIComponent(deletingUser.metadata.name)}`, { method: 'DELETE' });
      toast.ok(`User ${deletingUser.metadata.name} deleted`);
      setDeletingUser(null);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const createBinding = async () => {
    if (!/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(bindForm.name.trim())) {
      toast.err(new Error('Binding name must contain lowercase letters, digits and dashes only.'));
      return;
    }
    if (!bindForm.user.trim()) {
      toast.err(new Error('Select a user.'));
      return;
    }
    setBusy(true);
    try {
      await api('/api/v1/access/rolebindings', {
        method: 'POST',
        body: {
          apiVersion: 'bowline.io/v1',
          kind: 'RoleBinding',
          metadata: { name: bindForm.name.trim() },
          spec: { subjects: [{ kind: 'User', name: bindForm.user.trim() }], roleRef: { kind: 'Role', name: bindForm.role } },
        },
      });
      toast.ok(`Binding ${bindForm.name.trim()} created`);
      setBindOpen(false);
      setBindForm({ name: '', user: '', role: 'operator' });
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const removeBinding = async () => {
    if (!deletingBinding) return;
    setBusy(true);
    try {
      await api(`/api/v1/access/rolebindings/${encodeURIComponent(deletingBinding.metadata.name)}`, { method: 'DELETE' });
      toast.ok(`Binding ${deletingBinding.metadata.name} deleted`);
      setDeletingBinding(null);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title="Access & audit"
        subtitle="Users authenticate with a password and receive a signed session token. RBAC roles are bound to users; every request is checked against the role's rules and the default is deny. Mutations and access to sensitive resources are recorded in the audit log."
      />
      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'users', label: 'Users' },
          { id: 'roles', label: 'Roles' },
          { id: 'rolebindings', label: 'Role bindings' },
          { id: 'audit', label: 'Audit log' },
        ]}
      />

      {tab === 'users' && (
        <div className="flex flex-col gap-4">
          <div className="flex justify-end">
            <button type="button" className="btn btn-primary btn-sm" onClick={() => setCreateOpen(true)}>
              New user
            </button>
          </div>
          {users.error && <ErrorBox error={users.error} />}
          {!users.data ? (
            <Spinner />
          ) : users.data.items.length === 0 ? (
            <Empty title="No users" />
          ) : (
            <Card bodyClass="">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>User</th>
                      <th>Display name</th>
                      <th>Roles</th>
                      <th>Status</th>
                      <th>Last login</th>
                      <th>Created</th>
                      <th className="text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {users.data.items.map((u) => (
                      <tr key={u.metadata.name}>
                        <td className="font-medium text-slate-200">{u.metadata.name}</td>
                        <td className="text-slate-300">{u.spec.displayName || '—'}</td>
                        <td>
                          <div className="flex flex-wrap gap-1">
                            {(u.roles ?? []).map((r) => (
                              <Badge key={r} tone={r === 'cluster-admin' ? 'amber' : r === 'operator' ? 'cyan' : 'slate'}>
                                {r}
                              </Badge>
                            ))}
                            {(u.roles ?? []).length === 0 && <Badge tone="slate">no roles</Badge>}
                          </div>
                        </td>
                        <td>
                          <PhaseBadge value={!u.spec.disabled} />
                        </td>
                        <td className="text-xs text-slate-400">{u.status?.lastLoginAt ? `${fmtDateTime(u.status.lastLoginAt)} (${timeAgo(u.status.lastLoginAt)})` : 'never'}</td>
                        <td className="text-xs text-slate-400">{timeAgo(u.metadata.createdAt)}</td>
                        <td>
                          <div className="flex justify-end gap-1.5">
                            <button type="button" className="btn btn-sm" disabled={u.metadata.name === 'admin'} title={u.metadata.name === 'admin' ? 'The bootstrap admin cannot be disabled' : undefined} onClick={() => void toggleDisabled(u)}>
                              {u.spec.disabled ? 'Enable' : 'Disable'}
                            </button>
                            <button type="button" className="btn btn-sm btn-danger" disabled={u.metadata.name === 'admin'} title={u.metadata.name === 'admin' ? 'The bootstrap admin cannot be deleted' : undefined} onClick={() => setDeletingUser(u)}>
                              Delete
                            </button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Card>
          )}
          <p className="text-[11px] text-slate-500">There is no self-service password change API yet; an administrator can change a password with PUT /api/v1/access/users/NAME.</p>
        </div>
      )}

      {tab === 'roles' && (
        <div className="flex flex-col gap-4">
          {roles.error && <ErrorBox error={roles.error} />}
          {!roles.data ? (
            <Spinner />
          ) : (
            roles.data.items.map((r) => (
              <Card
                key={r.metadata.name}
                title={
                  <span className="flex items-center gap-2">
                    {r.metadata.name}
                    {r.metadata.labels?.['bowline.io/builtin'] === 'true' && <Badge tone="slate">built-in</Badge>}
                  </span>
                }
                subtitle={r.spec.description}
              >
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Resources</th>
                        <th>Verbs</th>
                      </tr>
                    </thead>
                    <tbody>
                      {r.spec.rules.map((rule, i) => (
                        <tr key={i}>
                          <td>
                            <div className="flex flex-wrap gap-1">
                              {rule.resources.map((res) => (
                                <Badge key={res} tone="cyan">
                                  {res}
                                </Badge>
                              ))}
                            </div>
                          </td>
                          <td>
                            <div className="flex flex-wrap gap-1">
                              {rule.verbs.map((v) => (
                                <Badge key={v} tone="slate">
                                  {v}
                                </Badge>
                              ))}
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </Card>
            ))
          )}
        </div>
      )}

      {tab === 'rolebindings' && (
        <div className="flex flex-col gap-4">
          <div className="flex justify-end">
            <button type="button" className="btn btn-primary btn-sm" onClick={() => setBindOpen(true)}>
              New role binding
            </button>
          </div>
          {bindings.error && <ErrorBox error={bindings.error} />}
          {!bindings.data ? (
            <Spinner />
          ) : bindings.data.items.length === 0 ? (
            <Empty title="No role bindings" />
          ) : (
            <Card bodyClass="">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Subjects</th>
                      <th>Role</th>
                      <th className="text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {bindings.data.items.map((b) => (
                      <tr key={b.metadata.name}>
                        <td className="font-medium text-slate-200">{b.metadata.name}</td>
                        <td>
                          <div className="flex flex-wrap gap-1">
                            {b.spec.subjects.map((s, i) => (
                              <Badge key={i} tone="slate">
                                {s.kind}:{s.name}
                              </Badge>
                            ))}
                          </div>
                        </td>
                        <td>
                          <Badge tone="cyan">{b.spec.roleRef.name}</Badge>
                        </td>
                        <td>
                          <div className="flex justify-end">
                            <button type="button" className="btn btn-sm btn-danger" disabled={b.metadata.name === 'admin'} title={b.metadata.name === 'admin' ? 'The admin binding is required to keep an administrator' : undefined} onClick={() => setDeletingBinding(b)}>
                              Delete
                            </button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Card>
          )}
        </div>
      )}

      {tab === 'audit' && (
        <div className="flex flex-col gap-4">
          <Card bodyClass="card-body">
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
              <Field label="Actor">
                <input className="input" placeholder="admin" value={auditFilter.actor} onChange={(e) => setAuditFilter({ ...auditFilter, actor: e.target.value })} />
              </Field>
              <Field label="Resource">
                <input className="input" placeholder="workloads" value={auditFilter.resource} onChange={(e) => setAuditFilter({ ...auditFilter, resource: e.target.value })} />
              </Field>
              <Field label="Verb">
                <input className="input" placeholder="create" value={auditFilter.verb} onChange={(e) => setAuditFilter({ ...auditFilter, verb: e.target.value })} />
              </Field>
              <Field label="Limit">
                <select className="input" value={auditFilter.limit} onChange={(e) => setAuditFilter({ ...auditFilter, limit: e.target.value })}>
                  {['50', '100', '200', '500'].map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
              </Field>
              <div className="flex items-end">
                <button type="button" className="btn" onClick={() => void audit.refetch()}>
                  Refresh
                </button>
              </div>
            </div>
          </Card>
          {audit.error && <ErrorBox error={audit.error} />}
          {!audit.data ? (
            <Spinner />
          ) : audit.data.items.length === 0 ? (
            <Empty title="No audit records match" hint="Mutations (create, update, delete, scale, approve, reject), authentication events and reads of secrets, access and audit resources are recorded." />
          ) : (
            <Card bodyClass="">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Time</th>
                      <th>Actor</th>
                      <th>Verb</th>
                      <th>Resource</th>
                      <th>Target</th>
                      <th>Result</th>
                      <th>IP</th>
                      <th>Message</th>
                    </tr>
                  </thead>
                  <tbody>
                    {[...audit.data.items].reverse().map((r) => (
                      <tr key={r.id}>
                        <td className="whitespace-nowrap text-xs text-slate-400">{fmtDateTime(r.time)}</td>
                        <td className="text-xs">
                          <span className="font-medium text-slate-200">{r.actor}</span>
                          <span className="ml-1 text-slate-500">({r.actorType})</span>
                        </td>
                        <td className="mono text-xs">{r.verb}</td>
                        <td className="mono text-xs text-cyan-300/90">{r.resource}</td>
                        <td className="text-xs text-slate-300">{r.name ? `${r.namespace ? r.namespace + '/' : ''}${r.name}` : '—'}</td>
                        <td>
                          <Badge tone={r.result === 'allowed' || r.result === 'success' || r.result === 'ok' ? 'green' : r.result === 'denied' ? 'red' : 'amber'}>
                            {r.result} {r.statusCode}
                          </Badge>
                        </td>
                        <td className="mono text-[11px] text-slate-500">{r.ip || '—'}</td>
                        <td className="max-w-[360px] text-xs text-slate-400">{r.message || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Card>
          )}
        </div>
      )}

      {/* Create user */}
      <Modal open={createOpen} title="New user" onClose={() => setCreateOpen(false)}>
        <div className="flex flex-col gap-3">
          <Field label="Username" hint="Lowercase letters, digits and dashes.">
            <input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="alice" />
          </Field>
          <Field label="Display name">
            <input className="input" value={form.displayName} onChange={(e) => setForm({ ...form, displayName: e.target.value })} placeholder="Alice Operator" />
          </Field>
          <Field label="Initial password" hint="At least 8 characters. Give it to the user through a secure channel.">
            <input className="input" type="password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} autoComplete="new-password" />
          </Field>
          <Field label="Bind to role" hint="cluster-admin: everything; operator: manage workloads, nodes and approvals; viewer: read-only.">
            <select className="input" value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value })}>
              <option value="viewer">viewer</option>
              <option value="operator">operator</option>
              <option value="cluster-admin">cluster-admin</option>
              <option value="none">no role (no access until bound)</option>
            </select>
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setCreateOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void createUser()}>
              {busy ? 'Creating…' : 'Create user'}
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={deletingUser !== null} title={`Delete user ${deletingUser?.metadata.name ?? ''}`} onClose={() => setDeletingUser(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">The user is removed immediately and cannot log in again. Existing sessions become invalid because the user no longer exists. Role bindings that name this user are left in place.</p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeletingUser(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void removeUser()}>
              Delete user
            </button>
          </div>
        </div>
      </Modal>

      {/* Create role binding */}
      <Modal open={bindOpen} title="New role binding" onClose={() => setBindOpen(false)}>
        <div className="flex flex-col gap-3">
          <Field label="Binding name">
            <input className="input" value={bindForm.name} onChange={(e) => setBindForm({ ...bindForm, name: e.target.value })} placeholder="alice-operator" />
          </Field>
          <Field label="User">
            <select className="input" value={bindForm.user} onChange={(e) => setBindForm({ ...bindForm, user: e.target.value })}>
              <option value="">Select a user…</option>
              {(users.data?.items ?? []).map((u) => (
                <option key={u.metadata.name} value={u.metadata.name}>
                  {u.metadata.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Role">
            <select className="input" value={bindForm.role} onChange={(e) => setBindForm({ ...bindForm, role: e.target.value })}>
              {(roleNames.data?.items ?? []).map((r) => (
                <option key={r.metadata.name} value={r.metadata.name}>
                  {r.metadata.name}
                </option>
              ))}
            </select>
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setBindOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void createBinding()}>
              {busy ? 'Creating…' : 'Create binding'}
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={deletingBinding !== null} title={`Delete binding ${deletingBinding?.metadata.name ?? ''}`} onClose={() => setDeletingBinding(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">Users affected by this binding lose the permissions it granted on their next request.</p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeletingBinding(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void removeBinding()}>
              Delete binding
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
