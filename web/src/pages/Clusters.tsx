import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Cluster } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, CopyButton, Empty, ErrorBox, Field, Modal, PageHeader, PhaseBadge, ProgressBar, Spinner, useToast, usageTone } from '../components/ui';
import { fmtBytes, fmtCPU, fmtPct, timeAgo } from '../format';

export default function Clusters() {
  const toast = useToast();
  const qc = useQueryClient();
  const clusters = useApi<{ items: Cluster[] }>(['clusters'], '/api/v1/clusters', 10000);
  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [region, setRegion] = useState('');
  const [busy, setBusy] = useState(false);
  const [tokenFor, setTokenFor] = useState<string | null>(null);
  const [joinToken, setJoinToken] = useState('');
  const [tokenError, setTokenError] = useState('');
  const [deleting, setDeleting] = useState<string | null>(null);

  const refresh = () => void qc.invalidateQueries({ queryKey: ['clusters'] });

  const create = async () => {
    setBusy(true);
    try {
      await api<Cluster>('/api/v1/clusters', {
        method: 'POST',
        body: {
          apiVersion: 'bowline.io/v1',
          kind: 'Cluster',
          metadata: { name: name.trim() },
          spec: { description: description.trim(), region: region.trim() },
        },
      });
      toast.ok(`Cluster ${name.trim()} created`);
      setCreateOpen(false);
      setName('');
      setDescription('');
      setRegion('');
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const showToken = async (cluster: string) => {
    setTokenFor(cluster);
    setJoinToken('');
    setTokenError('');
    try {
      const res = await api<{ token?: string }>(`/api/v1/clusters/${encodeURIComponent(cluster)}/join-token`);
      setJoinToken(res.token ?? '');
    } catch (err) {
      setTokenError((err as Error).message);
    }
  };

  const rotate = async () => {
    try {
      const res = await api<{ token?: string }>('/api/v1/access/join-token/rotate', { method: 'POST' });
      setJoinToken(res.token ?? '');
      toast.ok('Join token rotated. Existing nodes keep their credentials; new registrations need the new token.');
      refresh();
    } catch (err) {
      toast.err(err);
    }
  };

  const remove = async (cluster: string) => {
    setDeleting(cluster);
    try {
      await api(`/api/v1/clusters/${encodeURIComponent(cluster)}`, { method: 'DELETE' });
      toast.ok(`Cluster ${cluster} deleted`);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setDeleting(null);
    }
  };

  return (
    <div>
      <PageHeader
        title="Clusters"
        subtitle="Clusters group nodes and workloads. Bowline ships with one local cluster; additional clusters are registered by agents with a cluster name. Federation and multi-cluster scheduling are not implemented yet."
        actions={
          <button type="button" className="btn btn-primary btn-sm" onClick={() => setCreateOpen(true)}>
            New cluster
          </button>
        }
      />
      {clusters.error && <ErrorBox error={clusters.error} onRetry={() => void clusters.refetch()} />}
      {!clusters.data ? (
        <Spinner />
      ) : clusters.data.items.length === 0 ? (
        <Empty title="No clusters" hint="The local cluster is created automatically at first start." />
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {clusters.data.items.map((c) => {
            const cpuPct = c.status.cpuCapacityMilli ? ((c.status.cpuScheduledMilli ?? 0) / c.status.cpuCapacityMilli) * 100 : 0;
            const memPct = c.status.memoryCapacityBytes ? ((c.status.memoryScheduledBytes ?? 0) / c.status.memoryCapacityBytes) * 100 : 0;
            return (
              <Card
                key={c.metadata.name}
                title={
                  <span className="flex items-center gap-2">
                    {c.metadata.name}
                    <PhaseBadge value={c.status.health ?? 'unknown'} />
                  </span>
                }
                subtitle={c.spec.description || 'No description'}
                actions={
                  <>
                    <button type="button" className="btn btn-sm" onClick={() => void showToken(c.metadata.name)}>
                      Join token
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm btn-danger"
                      disabled={deleting === c.metadata.name || c.metadata.name === 'local'}
                      title={c.metadata.name === 'local' ? 'The local cluster cannot be deleted' : 'Delete this cluster'}
                      onClick={() => void remove(c.metadata.name)}
                    >
                      Delete
                    </button>
                  </>
                }
              >
                <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <div>
                    <dt className="text-[11px] uppercase tracking-wider text-slate-500">Nodes</dt>
                    <dd className="text-lg font-semibold text-slate-100">
                      {c.status.readyNodes ?? 0}/{c.status.nodeCount ?? 0}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-[11px] uppercase tracking-wider text-slate-500">Workloads</dt>
                    <dd className="text-lg font-semibold text-slate-100">{c.status.workloadCount ?? 0}</dd>
                  </div>
                  <div>
                    <dt className="text-[11px] uppercase tracking-wider text-slate-500">Running allocations</dt>
                    <dd className="text-lg font-semibold text-slate-100">{c.status.runningAllocations ?? 0}</dd>
                  </div>
                  <div>
                    <dt className="text-[11px] uppercase tracking-wider text-slate-500">Region</dt>
                    <dd className="text-sm text-slate-300">{c.spec.region || '—'}</dd>
                  </div>
                </dl>
                <div className="mt-4 flex flex-col gap-3">
                  <div>
                    <ProgressBar label={`CPU scheduled ${fmtPct(cpuPct)} (${fmtCPU(c.status.cpuScheduledMilli ?? 0)} of ${fmtCPU(c.status.cpuCapacityMilli ?? 0)})`} value={cpuPct} tone={usageTone(cpuPct)} />
                  </div>
                  <div>
                    <ProgressBar label={`Memory scheduled ${fmtPct(memPct)} (${fmtBytes(c.status.memoryScheduledBytes ?? 0)} of ${fmtBytes(c.status.memoryCapacityBytes ?? 0)})`} value={memPct} tone={usageTone(memPct)} />
                  </div>
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-2 text-[11px] text-slate-500">
                  <Badge tone="slate">namespace default</Badge>
                  {c.spec.labels && Object.entries(c.spec.labels).map(([k, v]) => <Badge key={k} tone="cyan">{k}={v}</Badge>)}
                  <span className="ml-auto">updated {timeAgo(c.status.updatedAt)}</span>
                </div>
              </Card>
            );
          })}
        </div>
      )}

      <Modal open={createOpen} title="New cluster" onClose={() => setCreateOpen(false)}>
        <div className="flex flex-col gap-3">
          <Field label="Name" hint="Lowercase letters, digits and dashes, up to 63 characters.">
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="edge-eu" />
          </Field>
          <Field label="Description">
            <input className="input" value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Edge cluster in Frankfurt" />
          </Field>
          <Field label="Region">
            <input className="input" value={region} onChange={(e) => setRegion(e.target.value)} placeholder="eu-central" />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" className="btn" onClick={() => setCreateOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy || !name.trim()} onClick={() => void create()}>
              {busy ? 'Creating…' : 'Create cluster'}
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={tokenFor !== null} title={`Join token — ${tokenFor ?? ''}`} onClose={() => setTokenFor(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-xs text-slate-400">
            Agents use this token only for their first registration. Each node then receives its own credential that is stored hashed on the server. Rotating the token does not
            disconnect existing nodes. Starting the server with <code className="mono">--client-ca</code> additionally requires agents to present a verified client certificate.
          </p>
          {tokenError ? (
            <ErrorBox error={new Error(tokenError)} />
          ) : !joinToken ? (
            <Spinner label="Loading token…" />
          ) : (
            <>
              <div className="flex items-center gap-2">
                <code className="mono flex-1 overflow-x-auto rounded-lg border border-ink-700 bg-ink-950/80 px-3 py-2 text-cyan-200">{joinToken}</code>
                <CopyButton text={joinToken} />
              </div>
              <pre className="mono overflow-x-auto rounded-lg border border-ink-700/60 bg-ink-950/80 p-3 text-slate-300">{`bowline-agent --server ${window.location.origin} --token ${joinToken} --name <node-name>`}</pre>
            </>
          )}
          <div className="flex justify-end gap-2">
            <button type="button" className="btn btn-warn" onClick={() => void rotate()}>
              Rotate token
            </button>
            <button type="button" className="btn" onClick={() => setTokenFor(null)}>
              Close
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
