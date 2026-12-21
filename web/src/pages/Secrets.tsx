import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Secret } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, Field, Modal, PageHeader, Spinner, useToast } from '../components/ui';
import { timeAgo } from '../format';

interface KeyValueRow {
  key: string;
  value: string;
}

export default function Secrets() {
  const toast = useToast();
  const qc = useQueryClient();
  const secrets = useApi<{ items: Secret[] }>(['secrets'], '/api/v1/secrets', 15000);
  const [createOpen, setCreateOpen] = useState(false);
  const [namespace, setNamespace] = useState('default');
  const [name, setName] = useState('');
  const [type, setType] = useState('opaque');
  const [rows, setRows] = useState<KeyValueRow[]>([{ key: '', value: '' }]);
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState<Secret | null>(null);

  const refresh = () => void qc.invalidateQueries({ queryKey: ['secrets', 'env'] });

  const openCreate = () => {
    setName('');
    setNamespace('default');
    setType('opaque');
    setRows([{ key: '', value: '' }]);
    setCreateOpen(true);
  };

  const create = async () => {
    if (!/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name.trim())) {
      toast.err(new Error('Secret name must contain lowercase letters, digits and dashes only.'));
      return;
    }
    const data: Record<string, string> = {};
    for (const r of rows) {
      if (!r.key.trim()) continue;
      if (r.value === '') {
        toast.err(new Error(`Key "${r.key}" has an empty value.`));
        return;
      }
      data[r.key.trim()] = r.value;
    }
    if (Object.keys(data).length === 0) {
      toast.err(new Error('Add at least one key and value.'));
      return;
    }
    setBusy(true);
    try {
      await api('/api/v1/secrets', { method: 'POST', body: { name: name.trim(), namespace: namespace.trim() || 'default', type: type.trim() || 'opaque', data } });
      toast.ok(`Secret ${namespace || 'default'}/${name.trim()} created. Values are encrypted at rest and never returned by the API.`);
      setCreateOpen(false);
      // Reset local form state so secret values do not linger in memory.
      setRows([{ key: '', value: '' }]);
      setName('');
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setBusy(true);
    try {
      await api(`/api/v1/secrets/${encodeURIComponent(deleting.metadata.namespace ?? 'default')}/${encodeURIComponent(deleting.metadata.name)}`, { method: 'DELETE' });
      toast.ok(`Secret ${deleting.metadata.name} deleted`);
      setDeleting(null);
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
        title="Secrets"
        subtitle="Secrets are encrypted at rest with AES-256-GCM using a key held on the server (or BOWLINE_ENCRYPTION_KEY). The API returns metadata and key names only; values are never sent back. Reading secret metadata is audited."
        actions={
          <button type="button" className="btn btn-primary btn-sm" onClick={openCreate}>
            New secret
          </button>
        }
      />

      <div className="mb-4 rounded-lg border border-cyan-500/30 bg-cyan-500/5 px-4 py-3 text-xs text-cyan-100/90">
        <span className="font-semibold">Injection: </span>
        workloads can now reference secret keys through <code className="mono">spec.secretEnv</code> (an env var name to a secret/key). The agent fetches the decrypted value at allocation start and injects it into the process environment. Values are never stored in the allocation spec or returned by the API; logs are not yet redacted, so avoid printing secrets.
      </div>

      {secrets.error && <ErrorBox error={secrets.error} onRetry={() => void secrets.refetch()} />}
      {!secrets.data ? (
        <Spinner />
      ) : secrets.data.items.length === 0 ? (
        <Empty title="No secrets stored" hint="Create a secret to store an encrypted key/value bundle on the control plane." action={<button type="button" className="btn btn-primary btn-sm mt-2" onClick={openCreate}>New secret</button>} />
      ) : (
        <Card bodyClass="">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Namespace</th>
                  <th>Name</th>
                  <th>Type</th>
                  <th>Keys</th>
                  <th>Updated</th>
                  <th className="text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {secrets.data.items.map((s) => (
                  <tr key={`${s.metadata.namespace}/${s.metadata.name}`}>
                    <td className="text-xs text-slate-400">{s.metadata.namespace || 'default'}</td>
                    <td className="font-medium text-slate-200">{s.metadata.name}</td>
                    <td>
                      <Badge tone="slate">{s.spec.type || 'opaque'}</Badge>
                    </td>
                    <td>
                      <div className="flex flex-wrap gap-1">
                        {(s.spec.keys ?? []).map((k) => (
                          <Badge key={k} tone="cyan">
                            {k}
                          </Badge>
                        ))}
                        {(s.spec.keys ?? []).length === 0 && <span className="text-xs text-slate-500">—</span>}
                      </div>
                    </td>
                    <td className="text-xs text-slate-400">{timeAgo(s.metadata.updatedAt ?? s.metadata.createdAt)}</td>
                    <td>
                      <div className="flex justify-end">
                        <button type="button" className="btn btn-sm btn-danger" onClick={() => setDeleting(s)}>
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
      <p className="mt-3 text-[11px] text-slate-500">
        Rotation: PUT /api/v1/secrets/NAMESPACE/NAME replaces the whole data map and requires the current resourceVersion. Only the key names and ciphertext are stored; values cannot be read back.
      </p>

      <Modal open={createOpen} title="New secret" onClose={() => setCreateOpen(false)} wide>
        <div className="flex flex-col gap-3">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label="Namespace">
              <input className="input" value={namespace} onChange={(e) => setNamespace(e.target.value)} />
            </Field>
            <Field label="Name">
              <input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="registry-pull" />
            </Field>
            <Field label="Type" hint="Application-defined hint, e.g. opaque, registry, tls.">
              <input className="input" value={type} onChange={(e) => setType(e.target.value)} />
            </Field>
          </div>
          <div>
            <div className="label">Data</div>
            <div className="flex flex-col gap-2">
              {rows.map((r, i) => (
                <div key={i} className="flex gap-2">
                  <input className="input mono" placeholder="key" value={r.key} onChange={(e) => setRows((cur) => cur.map((x, idx) => (idx === i ? { ...x, key: e.target.value } : x)))} />
                  <input className="input mono" type="password" placeholder="value (never shown again)" autoComplete="off" value={r.value} onChange={(e) => setRows((cur) => cur.map((x, idx) => (idx === i ? { ...x, value: e.target.value } : x)))} />
                  <button type="button" className="btn btn-sm btn-danger" disabled={rows.length === 1} onClick={() => setRows((cur) => cur.filter((_, idx) => idx !== i))}>
                    ✕
                  </button>
                </div>
              ))}
            </div>
            <button type="button" className="btn btn-sm mt-2" onClick={() => setRows((cur) => [...cur, { key: '', value: '' }])}>
              + Add key
            </button>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[11px] text-slate-500">Values are sent once over the API connection and stored encrypted. The server does not log request bodies.</span>
            <div className="flex gap-2">
              <button type="button" className="btn" onClick={() => setCreateOpen(false)}>
                Cancel
              </button>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void create()}>
                {busy ? 'Encrypting…' : 'Create secret'}
              </button>
            </div>
          </div>
        </div>
      </Modal>

      <Modal open={deleting !== null} title={`Delete secret ${deleting?.metadata.name ?? ''}`} onClose={() => setDeleting(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">The encrypted value is removed from the database immediately. This cannot be undone.</p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeleting(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void remove()}>
              Delete secret
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
