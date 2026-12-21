import { useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { type Allocation, type Node } from '../api';
import { useApi } from '../hooks';
import { LogViewer } from '../components/LogViewer';
import { HypothesisList, type HypothesisItem } from '../components/Decision';
import { Badge, Card, Empty, ErrorBox, Field, KV, Modal, PageHeader, PhaseBadge, Spinner, useToast } from '../components/ui';
import { fmtBytes, fmtDateTime, timeAgo } from '../format';

interface DiagnosisResponse {
  allocation: string;
  namespace: string;
  phase: string;
  failureReason: string;
  hypotheses: HypothesisItem[];
  uncertainty: string;
}

export default function Allocations() {
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const [phase, setPhase] = useState('');
  const [node, setNode] = useState('');
  const [workload, setWorkload] = useState('');
  const [selected, setSelected] = useState<Allocation | null>(null);
  const [diagnosing, setDiagnosing] = useState(false);

  const focus = params.get('focus') ?? '';
  const query = useMemo(() => {
    const q = new URLSearchParams();
    if (phase) q.set('phase', phase);
    if (node) q.set('node', node);
    if (workload.trim()) q.set('workload', workload.trim());
    const s = q.toString();
    return s ? `?${s}` : '';
  }, [phase, node, workload]);

  const allocs = useApi<{ items: Allocation[] }>(['allocations', 'list', query], `/api/v1/allocations${query}`, 4000);
  const nodes = useApi<{ items: Node[] }>(['nodes'], '/api/v1/nodes', 15000);
  const diagnosis = useApi<DiagnosisResponse>(
    ['diagnosis', selected?.metadata.namespace, selected?.metadata.name],
    selected ? `/api/v1/allocations/${encodeURIComponent(selected.metadata.namespace ?? 'default')}/${encodeURIComponent(selected.metadata.name)}/diagnosis` : null,
  );

  // Open an allocation from a deep link (?focus=name) once the list is loaded.
  useEffect(() => {
    if (!focus || !allocs.data) return;
    const found = allocs.data.items.find((a) => a.metadata.name === focus);
    if (found) setSelected(found);
  }, [focus, allocs.data]);

  const open = (a: Allocation) => {
    setSelected(a);
    setDiagnosing(false);
    const next = new URLSearchParams(params);
    next.set('focus', a.metadata.name);
    setParams(next, { replace: true });
  };
  const close = () => {
    setSelected(null);
    const next = new URLSearchParams(params);
    next.delete('focus');
    setParams(next, { replace: true });
  };

  const clearFilters = () => {
    setPhase('');
    setNode('');
    setWorkload('');
  };

  return (
    <div>
      <PageHeader
        title="Allocations"
        subtitle="An allocation is one instance (replica attempt) of a workload on a node. The agent reports its phase, PID/container, exit code, usage and logs. Failed allocations are restarted by the controller according to the restart policy and backoff."
      />

      <Card className="mb-4" bodyClass="card-body">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Field label="Workload">
            <input className="input" placeholder="workload name" value={workload} onChange={(e) => setWorkload(e.target.value)} />
          </Field>
          <Field label="Node">
            <select className="input" value={node} onChange={(e) => setNode(e.target.value)}>
              <option value="">All nodes</option>
              {(nodes.data?.items ?? []).map((n) => (
                <option key={n.metadata.name} value={n.metadata.name}>
                  {n.metadata.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Phase">
            <select className="input" value={phase} onChange={(e) => setPhase(e.target.value)}>
              <option value="">All phases</option>
              {['Pending', 'Scheduled', 'Starting', 'Running', 'Succeeded', 'Failed', 'Lost'].map((p) => (
                <option key={p} value={p}>
                  {p}
                </option>
              ))}
            </select>
          </Field>
          <div className="flex items-end gap-2">
            <button type="button" className="btn" onClick={clearFilters}>
              Clear filters
            </button>
            <button type="button" className="btn" onClick={() => void allocs.refetch()}>
              Refresh
            </button>
          </div>
        </div>
      </Card>

      {allocs.error && <ErrorBox error={allocs.error} onRetry={() => void allocs.refetch()} />}
      {!allocs.data ? (
        <Spinner />
      ) : allocs.data.items.length === 0 ? (
        <Empty title="No allocations match" hint="Allocations are created by the workload controller for each replica. Create or scale a workload to see allocations." />
      ) : (
        <Card bodyClass="">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Allocation</th>
                  <th>Workload</th>
                  <th>Node</th>
                  <th>Phase</th>
                  <th>Restarts</th>
                  <th>Usage</th>
                  <th>Age</th>
                  <th>Message</th>
                </tr>
              </thead>
              <tbody>
                {allocs.data.items.map((a) => (
                  <tr key={`${a.metadata.namespace}/${a.metadata.name}`} className="cursor-pointer" onClick={() => open(a)}>
                    <td className="mono text-cyan-300">{a.metadata.name}</td>
                    <td>
                      <Link to={`/workloads/${a.metadata.namespace}/${a.spec.workload}`} className="text-slate-200 hover:text-cyan-300 hover:underline" onClick={(e) => e.stopPropagation()}>
                        {a.spec.workload}
                      </Link>
                    </td>
                    <td className="text-slate-300">{a.spec.node || '—'}</td>
                    <td>
                      <PhaseBadge value={a.status.phase} />
                    </td>
                    <td className="tabular-nums">{a.status.restartCount ?? 0}</td>
                    <td className="mono text-[11px] text-slate-400">
                      {a.status.usage?.cpuUsedMilli ?? 0}m · {fmtBytes(a.status.usage?.memoryUsedBytes ?? 0)}
                    </td>
                    <td className="text-xs text-slate-400">{timeAgo(a.metadata.createdAt)}</td>
                    <td className="max-w-[280px] truncate text-xs text-slate-400" title={a.status.message}>
                      {a.status.message ?? '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      <Modal open={selected !== null} title={`Allocation ${selected?.metadata.name ?? ''}`} onClose={close} wide>
        {selected && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <PhaseBadge value={selected.status.phase} />
              <Badge tone="slate">namespace {selected.metadata.namespace}</Badge>
              <Badge tone="cyan">{selected.spec.runtime}</Badge>
              {selected.status.failureReason && <Badge tone="red">{selected.status.failureReason}</Badge>}
              {selected.status.health && selected.status.health !== 'Unknown' && <Badge tone={selected.status.health === 'Healthy' ? 'green' : 'amber'}>health: {selected.status.health}</Badge>}
              <Link to={`/workloads/${selected.metadata.namespace}/${selected.spec.workload}`} className="btn btn-sm ml-auto">
                Open workload
              </Link>
            </div>
            <dl className="grid gap-x-6 sm:grid-cols-2">
              <KV label="Workload">{selected.spec.workload}</KV>
              <KV label="Node">{selected.spec.node || 'not scheduled'}</KV>
              <KV label="Replica / attempt">{selected.spec.replica} / {selected.status.attempt ?? 0}</KV>
              <KV label="Restart count">{selected.status.restartCount ?? 0}</KV>
              <KV label="PID">{selected.status.pid || '—'}</KV>
              <KV label="Container">{selected.status.containerId || '—'}</KV>
              <KV label="Exit code">{selected.status.exitCode ?? '—'}</KV>
              <KV label="Health">{selected.status.health || '—'}</KV>
              <KV label="Started">{fmtDateTime(selected.status.startedAt)}</KV>
              <KV label="Finished">{fmtDateTime(selected.status.finishedAt)}</KV>
              <KV label="Last reported">{fmtDateTime(selected.status.lastReportedAt)} · {timeAgo(selected.status.lastReportedAt)}</KV>
              <KV label="Usage">
                {selected.status.usage?.cpuUsedMilli ?? 0}m CPU · {fmtBytes(selected.status.usage?.memoryUsedBytes ?? 0)} · {selected.status.usage?.processCount ?? 0} processes
              </KV>
              <KV label="Requests">
                {selected.spec.resources.requests.cpuMilli}m CPU · {fmtBytes(selected.spec.resources.requests.memoryBytes)}
              </KV>
              <KV label="Restart policy">{selected.spec.restartPolicy}</KV>
            </dl>
            {selected.status.message && <p className="text-sm text-slate-300">{selected.status.message}</p>}
            {selected.status.lastFailure && (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">
                <span className="font-semibold">Last failure: </span>
                {selected.status.lastFailure.reason} at {fmtDateTime(selected.status.lastFailure.occurredAt)} on {selected.status.lastFailure.node || 'unknown node'}
                {selected.status.lastFailure.exitCode !== undefined ? ` (exit ${selected.status.lastFailure.exitCode})` : ''} — {selected.status.lastFailure.message}
              </div>
            )}
            <div>
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-400">Failure diagnosis</h3>
                <button type="button" className="btn btn-sm" onClick={() => { setDiagnosing(true); void diagnosis.refetch(); }}>
                  Re-evaluate
                </button>
              </div>
              {diagnosis.error ? (
                <ErrorBox error={diagnosis.error} onRetry={() => void diagnosis.refetch()} />
              ) : !diagnosis.data && (diagnosing || !diagnosis.isFetched) ? (
                <Spinner />
              ) : (
                <>
                  <HypothesisList hypotheses={diagnosis.data?.hypotheses} emptyLabel="No failure hypotheses: this allocation has not failed. Hypotheses appear when an allocation fails or is lost." />
                  {diagnosis.data?.uncertainty && <p className="mt-2 text-[11px] text-slate-500">Uncertainty: {diagnosis.data.uncertainty}</p>}
                </>
              )}
            </div>
            <div>
              <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Logs of this allocation</h3>
              <LogViewer allocation={selected.metadata.name} namespace={selected.metadata.namespace} compact />
            </div>
            <div className="flex justify-end">
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  void navigator.clipboard?.writeText(selected.metadata.name).then(
                    () => toast.info(`Copied ${selected.metadata.name}`),
                    () => toast.info(selected.metadata.name),
                  );
                }}
              >
                Copy allocation name
              </button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
