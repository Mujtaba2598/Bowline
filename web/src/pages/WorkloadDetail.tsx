import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Allocation, type EventItem, type Workload } from '../api';
import { useApi, useLocalState } from '../hooks';
import { LogViewer } from '../components/LogViewer';
import { HypothesisList, RiskReportView, type HypothesisItem, type RiskReport } from '../components/Decision';
import { Badge, Card, Empty, ErrorBox, Field, JsonBlock, KV, Modal, PageHeader, PhaseBadge, Spinner, Tabs, useToast } from '../components/ui';
import { fmtBytes, fmtCPU, fmtDateTime, timeAgo } from '../format';

interface IncidentSummary {
  workload: string;
  namespace: string;
  phase: string;
  generatedAt: string;
  facts: string[];
  timeline: string[];
  hypotheses: HypothesisItem[];
  uncertainty: string;
}

interface DiagnosisResponse {
  allocation: string;
  namespace: string;
  phase: string;
  failureReason: string;
  hypotheses: HypothesisItem[];
  uncertainty: string;
}

export default function WorkloadDetail() {
  const { namespace = 'default', name = '' } = useParams();
  const toast = useToast();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [tab, setTab] = useLocalState<string>('bowline.wl.tab', 'overview');
  const [scaleOpen, setScaleOpen] = useState(false);
  const [scaleTo, setScaleTo] = useState('1');
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [openAlloc, setOpenAlloc] = useState<Allocation | null>(null);

  const base = `/api/v1/workloads/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
  const wl = useApi<Workload>(['workload', namespace, name], base, 4000);
  const allocs = useApi<{ items: Allocation[] }>(['allocations', namespace, name], `/api/v1/allocations?namespace=${encodeURIComponent(namespace)}&workload=${encodeURIComponent(name)}`, 4000);
  const events = useApi<{ items: EventItem[] }>(['events', 'workload', namespace, name], `/api/v1/events?kind=Workload&namespace=${encodeURIComponent(namespace)}&name=${encodeURIComponent(name)}&limit=50`, 6000);
  const risk = useApi<RiskReport>(['risk', namespace, name], tab === 'risk' ? `${base}/risk` : null);
  const incident = useApi<IncidentSummary>(['incident', namespace, name], tab === 'incident' ? `${base}/incident` : null);
  const diagnosis = useApi<DiagnosisResponse>(
    ['diagnosis', namespace, openAlloc?.metadata.name],
    openAlloc ? `/api/v1/allocations/${encodeURIComponent(namespace)}/${encodeURIComponent(openAlloc.metadata.name)}/diagnosis` : null,
  );

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['workload', namespace, name] });
    void qc.invalidateQueries({ queryKey: ['allocations'] });
    void qc.invalidateQueries({ queryKey: ['workloads'] });
  };

  if (wl.error) {
    return (
      <div>
        <PageHeader title={`Workload ${name}`} />
        <ErrorBox error={wl.error} onRetry={() => void wl.refetch()} />
        <Link to="/workloads" className="btn btn-sm mt-3">
          ← Back to workloads
        </Link>
      </div>
    );
  }
  if (!wl.data) {
    return (
      <div>
        <PageHeader title={`Workload ${name}`} />
        <Spinner />
      </div>
    );
  }
  const w = wl.data;

  const doScale = async () => {
    const n = Number(scaleTo);
    if (!Number.isInteger(n) || n < 0) {
      toast.err(new Error('Replicas must be a non-negative integer.'));
      return;
    }
    setBusy(true);
    try {
      await api(`${base}/scale`, { method: 'POST', body: { replicas: n } });
      toast.ok(`Scaled to ${n} replicas`);
      setScaleOpen(false);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const doDelete = async () => {
    setBusy(true);
    try {
      const res = await api<{ allocationsRemoved?: number }>(base, { method: 'DELETE' });
      toast.ok(`Workload deleted (${res?.allocationsRemoved ?? 0} allocations removed)`);
      navigate('/workloads');
    } catch (err) {
      toast.err(err);
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title={w.metadata.name}
        subtitle={
          <span className="flex flex-wrap items-center gap-2">
            <PhaseBadge value={w.status.phase} />
            <span>namespace {w.metadata.namespace}</span>
            <span>·</span>
            <span>runtime {w.spec.runtime}</span>
            <span>·</span>
            <span>created {fmtDateTime(w.metadata.createdAt)}</span>
            {w.status.message && <span className="text-slate-300">— {w.status.message}</span>}
          </span>
        }
        actions={
          <>
            <Link to="/workloads" className="btn btn-sm">
              ← Workloads
            </Link>
            <Link to={`/scheduling?workload=${encodeURIComponent(namespace + '/' + name)}`} className="btn btn-sm">
              Explain placement
            </Link>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              onClick={() => {
                setScaleTo(String(w.spec.replicas));
                setScaleOpen(true);
              }}
            >
              Scale
            </button>
            <button type="button" className="btn btn-sm btn-danger" onClick={() => setDeleteOpen(true)}>
              Delete
            </button>
          </>
        }
      />

      <div className="mb-4 grid grid-cols-2 gap-3 sm:grid-cols-5">
        <Card bodyClass="card-body py-3">
          <div className="text-[11px] uppercase tracking-wider text-slate-500">Desired replicas</div>
          <div className="text-2xl font-semibold text-slate-100">{w.spec.replicas}</div>
        </Card>
        <Card bodyClass="card-body py-3">
          <div className="text-[11px] uppercase tracking-wider text-slate-500">Ready</div>
          <div className="text-2xl font-semibold text-emerald-300">{w.status.readyReplicas ?? 0}</div>
        </Card>
        <Card bodyClass="card-body py-3">
          <div className="text-[11px] uppercase tracking-wider text-slate-500">Pending / failed</div>
          <div className="text-2xl font-semibold text-amber-300">
            {w.status.pendingReplicas ?? 0} <span className="text-sm text-slate-500">/</span> <span className="text-rose-300">{w.status.failedReplicas ?? 0}</span>
          </div>
        </Card>
        <Card bodyClass="card-body py-3">
          <div className="text-[11px] uppercase tracking-wider text-slate-500">Restarts total</div>
          <div className="text-2xl font-semibold text-slate-100">{w.status.restartsTotal ?? 0}</div>
        </Card>
        <Card bodyClass="card-body py-3">
          <div className="text-[11px] uppercase tracking-wider text-slate-500">Resources / replica</div>
          <div className="text-sm font-semibold text-slate-100">{fmtCPU(w.spec.resources.requests.cpuMilli)}</div>
          <div className="text-xs text-slate-400">{fmtBytes(w.spec.resources.requests.memoryBytes)}</div>
        </Card>
      </div>

      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'overview', label: 'Overview' },
          { id: 'logs', label: 'Logs' },
          { id: 'risk', label: 'Risk analysis' },
          { id: 'incident', label: 'Incident summary' },
          { id: 'events', label: 'Events', badge: events.data?.items.length },
          { id: 'manifest', label: 'Manifest' },
        ]}
      />

      {tab === 'overview' && (
        <div className="grid gap-4 xl:grid-cols-3">
          <Card title="Specification" className="xl:col-span-1">
            <dl className="divide-y divide-ink-800/70">
              <KV label="Runtime">{w.spec.runtime}</KV>
              <KV label="Image">{w.spec.image || '—'}</KV>
              <KV label="Command">
                <span className="mono">{[...(w.spec.command ?? []), ...(w.spec.args ?? [])].join(' ') || '—'}</span>
              </KV>
              <KV label="Restart policy">{w.spec.restartPolicy || 'Always'}</KV>
              <KV label="Scheduling strategy">{w.spec.schedulingStrategy || 'balanced (default)'}</KV>
              <KV label="Priority">{w.spec.priority ?? 0}</KV>
              <KV label="Requests">
                {fmtCPU(w.spec.resources.requests.cpuMilli)} CPU · {fmtBytes(w.spec.resources.requests.memoryBytes)}
              </KV>
              <KV label="Limits">
                {fmtCPU(w.spec.resources.limits?.cpuMilli)} CPU · {fmtBytes(w.spec.resources.limits?.memoryBytes)}
              </KV>
              <KV label="Node selector">
                {w.spec.nodeSelector && Object.keys(w.spec.nodeSelector).length > 0
                  ? Object.entries(w.spec.nodeSelector).map(([k, v]) => (
                      <Badge key={k} tone="cyan" title={`${k}=${v}`}>
                        {k}={v}
                      </Badge>
                    ))
                  : '—'}
              </KV>
              {w.spec.healthCheck && (
                <KV label="Health check">
                  {w.spec.healthCheck.type || 'process'} {w.spec.healthCheck.type === 'http' ? `:${w.spec.healthCheck.port}${w.spec.healthCheck.httpPath || '/'}` : ''}
                </KV>
              )}
              <KV label="Description">{w.spec.description || '—'}</KV>
            </dl>
            {w.status.conditions && w.status.conditions.length > 0 && (
              <div className="mt-3 border-t border-ink-800/70 pt-3">
                <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Conditions</div>
                <ul className="flex flex-col gap-1">
                  {w.status.conditions.map((c) => (
                    <li key={c.type} className="text-xs text-slate-300">
                      <span className="font-medium">{c.type}</span>={c.status} <span className="text-slate-500">({c.reason}) {c.message}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </Card>

          <Card className="xl:col-span-2" title="Allocations" subtitle="One allocation per replica. Click an allocation to inspect its status and diagnosis." actions={<Link to={`/logs?workload=${encodeURIComponent(namespace + '/' + name)}`} className="btn btn-sm">Open logs</Link>} bodyClass="">
            {allocs.error && <div className="p-4"><ErrorBox error={allocs.error} /></div>}
            {!allocs.data ? (
              <div className="p-4"><Spinner /></div>
            ) : allocs.data.items.length === 0 ? (
              <div className="p-4">
                <Empty title="No allocations" hint={w.spec.replicas === 0 ? 'The workload is scaled to zero. Use Scale to create replicas.' : 'The workload controller will create allocations shortly.'} />
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Allocation</th>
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
                      <tr key={a.metadata.name} className="cursor-pointer" onClick={() => setOpenAlloc(a)}>
                        <td className="mono text-cyan-300">{a.metadata.name}</td>
                        <td className="text-slate-300">{a.spec.node || '—'}</td>
                        <td>
                          <PhaseBadge value={a.status.phase} />
                        </td>
                        <td className="tabular-nums">{a.status.restartCount ?? 0}</td>
                        <td className="mono text-[11px] text-slate-400">
                          {a.status.usage?.cpuUsedMilli ?? 0}m · {fmtBytes(a.status.usage?.memoryUsedBytes ?? 0)}
                        </td>
                        <td className="text-xs text-slate-400">{timeAgo(a.metadata.createdAt)}</td>
                        <td className="max-w-[260px] truncate text-xs text-slate-400" title={a.status.message}>
                          {a.status.message ?? '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Card>
        </div>
      )}

      {tab === 'logs' && (
        <Card title="Logs" subtitle="stdout and stderr of every replica, shipped by the agent and stored on the control plane.">
          <LogViewer workload={name} namespace={namespace} />
        </Card>
      )}

      {tab === 'risk' && (
        <Card title="Deployment risk" subtitle="Deterministic analysis of the current placement, failure history and capacity headroom. Scores are heuristic, not a guarantee.">
          {risk.error ? <ErrorBox error={risk.error} onRetry={() => void risk.refetch()} /> : !risk.data ? <Spinner /> : <RiskReportView report={risk.data} />}
        </Card>
      )}

      {tab === 'incident' && (
        <Card title="Incident summary" subtitle="Correlates workload state, allocation failures, node health and recent events. Statements are observed facts or hypotheses, never confirmed causes.">
          {incident.error ? (
            <ErrorBox error={incident.error} onRetry={() => void incident.refetch()} />
          ) : !incident.data ? (
            <Spinner />
          ) : (
            <div className="grid gap-5 lg:grid-cols-2">
              <div className="flex flex-col gap-4">
                <div>
                  <div className="mb-1 flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                    Facts <PhaseBadge value={incident.data.phase} />
                  </div>
                  {incident.data.facts.length === 0 ? (
                    <p className="text-sm text-slate-500">No facts recorded yet.</p>
                  ) : (
                    <ul className="list-disc space-y-1 pl-5 text-sm text-slate-300">
                      {incident.data.facts.map((f, i) => (
                        <li key={i}>{f}</li>
                      ))}
                    </ul>
                  )}
                </div>
                <div>
                  <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Timeline</div>
                  {incident.data.timeline.length === 0 ? (
                    <p className="text-sm text-slate-500">No correlated events.</p>
                  ) : (
                    <ol className="flex flex-col gap-1.5 border-l border-ink-700 pl-3 text-xs text-slate-300">
                      {incident.data.timeline.map((t, i) => (
                        <li key={i}>{t}</li>
                      ))}
                    </ol>
                  )}
                </div>
                {incident.data.uncertainty && <p className="text-xs text-slate-500">Uncertainty: {incident.data.uncertainty}</p>}
              </div>
              <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Hypotheses</div>
                <HypothesisList hypotheses={incident.data.hypotheses} />
              </div>
            </div>
          )}
        </Card>
      )}

      {tab === 'events' && (
        <Card title="Events" bodyClass="">
          {events.error ? (
            <div className="p-4"><ErrorBox error={events.error} /></div>
          ) : !events.data ? (
            <div className="p-4"><Spinner /></div>
          ) : events.data.items.length === 0 ? (
            <div className="p-4"><Empty title="No events for this workload yet" /></div>
          ) : (
            <div className="overflow-x-auto">
              <table className="table-base">
                <thead>
                  <tr>
                    <th>Time</th>
                    <th>Type</th>
                    <th>Reason</th>
                    <th>Severity</th>
                    <th>Actor</th>
                    <th>Message</th>
                  </tr>
                </thead>
                <tbody>
                  {events.data.items.map((e) => (
                    <tr key={e.id}>
                      <td className="whitespace-nowrap text-xs text-slate-400">{fmtDateTime(e.timestamp)}</td>
                      <td className="text-xs">{e.type}</td>
                      <td className="text-xs font-medium text-slate-200">{e.reason}</td>
                      <td><PhaseBadge value={e.severity} /></td>
                      <td className="text-xs text-slate-400">{e.actor || e.source}</td>
                      <td className="text-xs text-slate-300">{e.message}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      )}

      {tab === 'manifest' && (
        <Card title="Manifest" subtitle="The stored resource. It can be edited and applied with bowlinectl apply -f.">
          <JsonBlock value={w} maxHeight="600px" />
        </Card>
      )}

      <Modal open={scaleOpen} title={`Scale ${w.metadata.name}`} onClose={() => setScaleOpen(false)}>
        <div className="flex flex-col gap-3">
          <Field label="Replicas">
            <input className="input" type="number" min={0} value={scaleTo} onChange={(e) => setScaleTo(e.target.value)} autoFocus />
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setScaleOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void doScale()}>
              Apply scale
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={deleteOpen} title={`Delete ${w.metadata.name}`} onClose={() => setDeleteOpen(false)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">All allocations are stopped and removed from their nodes. This cannot be undone.</p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeleteOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void doDelete()}>
              Delete workload
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={openAlloc !== null} title={`Allocation ${openAlloc?.metadata.name ?? ''}`} onClose={() => setOpenAlloc(null)} wide>
        {openAlloc && (
          <div className="flex flex-col gap-4">
            <dl className="grid gap-x-6 sm:grid-cols-2">
              <KV label="Phase"><PhaseBadge value={openAlloc.status.phase} /></KV>
              <KV label="Node">{openAlloc.spec.node || '—'}</KV>
              <KV label="Runtime">{openAlloc.spec.runtime}</KV>
              <KV label="Attempt / restarts">
                {openAlloc.status.attempt ?? 0} / {openAlloc.status.restartCount ?? 0}
              </KV>
              <KV label="PID / container">{openAlloc.status.pid || '—'} {openAlloc.status.containerId ? `· ${openAlloc.status.containerId.slice(0, 12)}` : ''}</KV>
              <KV label="Exit code">{openAlloc.status.exitCode ?? '—'}</KV>
              <KV label="Started">{fmtDateTime(openAlloc.status.startedAt)}</KV>
              <KV label="Finished">{fmtDateTime(openAlloc.status.finishedAt)}</KV>
              <KV label="Usage">
                {openAlloc.status.usage?.cpuUsedMilli ?? 0}m CPU · {fmtBytes(openAlloc.status.usage?.memoryUsedBytes ?? 0)}
              </KV>
              <KV label="Failure reason">{openAlloc.status.failureReason || '—'}</KV>
            </dl>
            {openAlloc.status.message && <p className="text-sm text-slate-300">{openAlloc.status.message}</p>}
            {openAlloc.status.lastFailure && (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">
                Last failure: {openAlloc.status.lastFailure.reason} at {fmtDateTime(openAlloc.status.lastFailure.occurredAt)} on {openAlloc.status.lastFailure.node || 'unknown node'}
                {openAlloc.status.lastFailure.exitCode !== undefined ? ` (exit ${openAlloc.status.lastFailure.exitCode})` : ''} — {openAlloc.status.lastFailure.message}
              </div>
            )}
            <div>
              <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Failure diagnosis</h3>
              {diagnosis.error ? <ErrorBox error={diagnosis.error} /> : !diagnosis.data ? <Spinner /> : <HypothesisList hypotheses={diagnosis.data.hypotheses} />}
            </div>
            <div>
              <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Logs of this allocation</h3>
              <LogViewer allocation={openAlloc.metadata.name} namespace={namespace} compact />
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
