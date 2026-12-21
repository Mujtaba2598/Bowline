import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Allocation, type Node } from '../api';
import { useApi } from '../hooks';
import { AreaChart } from '../components/charts';
import { Badge, Card, Empty, ErrorBox, Field, KV, Modal, PageHeader, PhaseBadge, ProgressBar, Spinner, useToast, usageTone } from '../components/ui';
import { fmtBytes, fmtCPU, fmtPct, timeAgo } from '../format';

function NodeDetail({ node, onClose }: { node: Node; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [metric, setMetric] = useState<'cpuPercent' | 'memoryPercent'>('cpuPercent');
  const [cordonOpen, setCordonOpen] = useState(false);
  const [reason, setReason] = useState('maintenance');
  const [busy, setBusy] = useState(false);
  const history = useApi<{ points: { timestamp: string; value: number }[] }>(
    ['metrics', 'history', 'node', node.metadata.name, metric],
    `/api/v1/metrics/history?kind=node&name=${encodeURIComponent(node.metadata.name)}&metric=${metric}&windowSeconds=900`,
    10000,
  );
  const allocs = useApi<{ items: Allocation[] }>(
    ['allocations', 'node', node.metadata.name],
    `/api/v1/allocations?node=${encodeURIComponent(node.metadata.name)}`,
    5000,
  );
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['nodes'] });
    void qc.invalidateQueries({ queryKey: ['allocations'] });
  };

  const patch = async (body: Record<string, unknown>, okMsg: string) => {
    setBusy(true);
    try {
      await api(`/api/v1/nodes/${encodeURIComponent(node.metadata.name)}`, { method: 'PATCH', body });
      toast.ok(okMsg);
      setCordonOpen(false);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (node.status.phase === 'Ready') {
      toast.err(new Error('Only a node that is not ready can be deleted; stop its agent first.'));
      return;
    }
    setBusy(true);
    try {
      await api(`/api/v1/nodes/${encodeURIComponent(node.metadata.name)}`, { method: 'DELETE' });
      toast.ok(`Node ${node.metadata.name} deleted`);
      onClose();
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const s = node.status;
  return (
    <Card
      title={
        <span className="flex items-center gap-2">
          <span>Node {node.metadata.name}</span>
          <PhaseBadge value={s.phase} />
          {node.spec.unschedulable && <Badge tone="amber">cordoned{node.spec.cordonReason ? `: ${node.spec.cordonReason}` : ''}</Badge>}
        </span>
      }
      subtitle={`Heartbeat ${timeAgo(s.heartbeatAt)} · registered ${timeAgo(s.registeredAt)} · cluster ${node.spec.cluster || 'local'}`}
      actions={
        <>
          {node.spec.unschedulable ? (
            <button type="button" className="btn btn-sm btn-primary" disabled={busy} onClick={() => void patch({ unschedulable: false, cordonReason: '' }, `Node ${node.metadata.name} uncordoned`)}>
              Uncordon
            </button>
          ) : (
            <button type="button" className="btn btn-sm btn-warn" disabled={busy} onClick={() => setCordonOpen(true)}>
              Cordon
            </button>
          )}
          <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => void remove()} title="Delete a node that is not ready">
            Delete
          </button>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            Close
          </button>
        </>
      }
    >
      <div className="grid gap-5 lg:grid-cols-2">
        <div>
          <dl className="divide-y divide-ink-800/70">
            <KV label="CPU">
              {fmtCPU(s.capacity.cpuMilli)} capacity · {fmtCPU(s.allocatable.cpuMilli)} allocatable · {fmtCPU(s.allocated?.cpuMilli ?? 0)} allocated
            </KV>
            <KV label="Memory">
              {fmtBytes(s.capacity.memoryBytes)} capacity · {fmtBytes(s.allocatable.memoryBytes)} allocatable · {fmtBytes(s.allocated?.memoryBytes ?? 0)} allocated
            </KV>
            <KV label="GPU">{s.capacity.gpu ?? 0} devices</KV>
            <KV label="Measured usage">
              CPU {fmtPct(s.usage?.cpuPercent)} · memory {fmtPct(s.usage?.memoryPercent)}
            </KV>
            <KV label="OS / architecture">
              {s.systemInfo?.os} {s.systemInfo?.arch} · kernel {String(s.systemInfo?.kernelVersion || '—')}
            </KV>
            <KV label="Host">{String(s.systemInfo?.hostname || '—')} · {String(s.systemInfo?.cpuModel || 'CPU model unknown')}</KV>
            <KV label="Labels">
              <span className="flex flex-wrap gap-1">
                {Object.entries(node.metadata.labels ?? {}).length === 0 && '—'}
                {Object.entries(node.metadata.labels ?? {}).map(([k, v]) => (
                  <Badge key={k} tone="cyan">{k}={v}</Badge>
                ))}
              </span>
            </KV>
            <KV label="Message">{s.message || '—'}</KV>
            {s.conditions && s.conditions.length > 0 && (
              <KV label="Conditions">
                <ul className="flex flex-col gap-1">
                  {s.conditions.map((c) => (
                    <li key={c.type} className="text-xs text-slate-300">
                      <span className="font-medium">{c.type}</span>={c.status} <span className="text-slate-500">({c.reason}) {c.message}</span>
                    </li>
                  ))}
                </ul>
              </KV>
            )}
          </dl>
          <div className="mt-4 flex flex-col gap-3">
            <ProgressBar label={`CPU used ${fmtPct(s.usage?.cpuPercent)}`} value={s.usage?.cpuPercent ?? 0} tone={usageTone(s.usage?.cpuPercent ?? 0)} />
            <ProgressBar label={`Memory used ${fmtPct(s.usage?.memoryPercent)}`} value={s.usage?.memoryPercent ?? 0} tone={usageTone(s.usage?.memoryPercent ?? 0)} />
          </div>
        </div>
        <div className="flex flex-col gap-4">
          <div>
            <div className="mb-2 flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-400">Node {metric === 'cpuPercent' ? 'CPU' : 'memory'} usage — 15 min</h3>
              <div className="flex gap-1">
                <button type="button" className={`btn btn-sm ${metric === 'cpuPercent' ? 'btn-primary' : ''}`} onClick={() => setMetric('cpuPercent')}>
                  CPU
                </button>
                <button type="button" className={`btn btn-sm ${metric === 'memoryPercent' ? 'btn-primary' : ''}`} onClick={() => setMetric('memoryPercent')}>
                  Memory
                </button>
              </div>
            </div>
            {history.error ? <ErrorBox error={history.error} /> : <AreaChart points={history.data?.points ?? []} color={metric === 'cpuPercent' ? '#22d3ee' : '#a78bfa'} />}
          </div>
          <div>
            <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Runtimes</h3>
            <ul className="flex flex-col gap-1.5">
              {(s.runtimes ?? []).map((rt) => (
                <li key={rt.name} className="flex flex-wrap items-center gap-2 rounded-lg border border-ink-700/60 bg-ink-950/50 px-3 py-2 text-xs">
                  <span className="mono text-slate-200">{rt.name}</span>
                  <PhaseBadge value={rt.available} />
                  <span className="text-slate-500">{rt.version || 'no version'}</span>
                  {rt.message && <span className="w-full text-slate-500">{rt.message}</span>}
                </li>
              ))}
              {(s.runtimes ?? []).length === 0 && <li className="text-xs text-slate-500">No runtime information reported.</li>}
            </ul>
          </div>
          <div>
            <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Allocations on this node</h3>
            {!allocs.data ? (
              <Spinner />
            ) : allocs.data.items.length === 0 ? (
              <Empty title="No allocations on this node" />
            ) : (
              <ul className="flex flex-col gap-1">
                {allocs.data.items.map((a) => (
                  <li key={a.metadata.name} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-ink-700/60 bg-ink-950/50 px-3 py-1.5 text-xs">
                    <Link to={`/allocations?focus=${encodeURIComponent(a.metadata.name)}`} className="mono text-cyan-300 hover:underline">
                      {a.metadata.name}
                    </Link>
                    <span className="text-slate-500">workload {a.spec.workload}</span>
                    <PhaseBadge value={a.status.phase} />
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </div>

      <Modal open={cordonOpen} title={`Cordon ${node.metadata.name}`} onClose={() => setCordonOpen(false)}>
        <div className="flex flex-col gap-3">
          <p className="text-xs text-slate-400">
            A cordoned node accepts no new allocations. Running allocations keep running. To move workloads off the node, use the automation drain proposal (which requires approval) or
            scale the workload.
          </p>
          <Field label="Reason">
            <input className="input" value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setCordonOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-warn" disabled={busy} onClick={() => void patch({ unschedulable: true, cordonReason: reason }, `Node ${node.metadata.name} cordoned`)}>
              Cordon node
            </button>
          </div>
        </div>
      </Modal>
    </Card>
  );
}

export default function Nodes() {
  const nodes = useApi<{ items: Node[] }>(['nodes'], '/api/v1/nodes', 4000);
  const [selected, setSelected] = useState<string | null>(null);
  const current = nodes.data?.items.find((n) => n.metadata.name === selected) ?? null;

  return (
    <div>
      <PageHeader
        title="Nodes"
        subtitle="Nodes are hosts running bowline-agent. Capacity, measured usage, runtime availability and heartbeats are reported by the agent; the control plane marks a node NotReady when heartbeats stop."
      />
      {nodes.error && <ErrorBox error={nodes.error} onRetry={() => void nodes.refetch()} />}
      {!nodes.data ? (
        <Spinner />
      ) : nodes.data.items.length === 0 ? (
        <Empty
          title="No nodes registered"
          hint="Start an agent with the join token from the Clusters page: bowline-agent --server <url> --token <join-token> --name <node-name>."
        />
      ) : (
        <Card bodyClass="">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Phase</th>
                  <th>Schedulable</th>
                  <th>CPU allocated</th>
                  <th>CPU used</th>
                  <th>Memory used</th>
                  <th>Runtimes</th>
                  <th>Allocations</th>
                  <th>Heartbeat</th>
                </tr>
              </thead>
              <tbody>
                {nodes.data.items.map((n) => {
                  const cpuAllocPct = n.status.capacity?.cpuMilli ? ((n.status.allocated?.cpuMilli ?? 0) / n.status.capacity.cpuMilli) * 100 : 0;
                  const cpuUsed = n.status.usage?.cpuPercent ?? 0;
                  const memUsed = n.status.usage?.memoryPercent ?? 0;
                  return (
                    <tr key={n.metadata.name} className={`cursor-pointer ${selected === n.metadata.name ? 'bg-cyan-500/5' : ''}`} onClick={() => setSelected(n.metadata.name)}>
                      <td className="font-medium text-cyan-300">{n.metadata.name}</td>
                      <td>
                        <PhaseBadge value={n.status.phase} />
                      </td>
                      <td>{n.spec.unschedulable ? <Badge tone="amber">cordoned</Badge> : <Badge tone="green">yes</Badge>}</td>
                      <td className="w-36">
                        <div className="text-xs tabular-nums text-slate-300">{(n.status.allocated?.cpuMilli ?? 0)}m / {n.status.capacity?.cpuMilli ?? 0}m</div>
                        <ProgressBar value={cpuAllocPct} tone={usageTone(cpuAllocPct)} className="mt-1" />
                      </td>
                      <td className="w-32">
                        <div className="text-xs tabular-nums text-slate-300">{fmtPct(cpuUsed)}</div>
                        <ProgressBar value={cpuUsed} tone={usageTone(cpuUsed)} className="mt-1" />
                      </td>
                      <td className="w-32">
                        <div className="text-xs tabular-nums text-slate-300">{fmtPct(memUsed)}</div>
                        <ProgressBar value={memUsed} tone={usageTone(memUsed)} className="mt-1" />
                      </td>
                      <td>
                        <div className="flex flex-wrap gap-1">
                          {(n.status.runtimes ?? []).map((rt) => (
                            <Badge key={rt.name} tone={rt.available ? 'green' : 'slate'} title={rt.message}>
                              {rt.name} {rt.available ? '✓' : '✗'}
                            </Badge>
                          ))}
                        </div>
                      </td>
                      <td className="tabular-nums">{n.status.allocationCount ?? 0}</td>
                      <td className="text-xs text-slate-400">{timeAgo(n.status.heartbeatAt)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </Card>
      )}
      {current && (
        <div className="mt-4">
          <NodeDetail node={current} onClose={() => setSelected(null)} />
        </div>
      )}
    </div>
  );
}
