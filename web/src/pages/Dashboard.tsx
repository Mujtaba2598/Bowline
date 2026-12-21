import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useApi } from '../hooks';
import { AreaChart } from '../components/charts';
import { Badge, Card, Empty, ErrorBox, PageHeader, PhaseBadge, ProgressBar, Spinner, Stat, usageTone } from '../components/ui';
import { fmtBytes, fmtCPU, fmtDateTime, fmtPct, timeAgo } from '../format';
import type { Approval, EventItem, Node, Recommendation, Workload } from '../api';

interface ClusterMetrics {
  collectedAt: string;
  nodes: {
    total: number;
    ready: number;
    notReady: number;
    cpuCapacityMilli: number;
    cpuAllocatedMilli: number;
    cpuUsedMilli: number;
    cpuAllocatedPercent: number;
    cpuUsedPercent: number;
    memoryCapacityBytes: number;
    memoryAllocatedBytes: number;
    memoryUsedBytes: number;
    memoryAllocatedPercent: number;
    memoryUsedPercent: number;
  };
  workloads: { total: number; running: number; degraded: number; pending: number; failed: number };
  allocations: { total: number; byPhase: Record<string, number> };
  scheduler: { pendingAllocations: number; trackedDecisions: number };
  intelligence: { openRecommendations: number; bySeverity: Record<string, number>; anomalies: number };
  automation: { actionsLastHour?: number; pendingApprovals?: number; enabledPolicies?: number };
}

interface HistoryResponse {
  points: { timestamp: string; value: number }[];
}

export default function Dashboard() {
  const metrics = useApi<ClusterMetrics>(['metrics', 'cluster'], '/api/v1/metrics/cluster', 5000);
  const nodes = useApi<{ items: Node[] }>(['nodes'], '/api/v1/nodes', 5000);
  const workloads = useApi<{ items: Workload[] }>(['workloads'], '/api/v1/workloads', 5000);
  const events = useApi<{ items: EventItem[] }>(['events', 'dashboard'], '/api/v1/events?limit=8', 5000);
  const recs = useApi<{ items: Recommendation[] }>(['recommendations', 'dashboard'], '/api/v1/recommendations?state=open', 15000);
  const approvals = useApi<{ items: Approval[] }>(['approvals', 'pending', 'dash'], '/api/v1/automation/approvals?state=pending', 10000);
  const [metric, setMetric] = useState<'cpuPercent' | 'memoryPercent'>('cpuPercent');
  const history = useApi<HistoryResponse>(
    ['metrics', 'history', 'cluster', metric],
    `/api/v1/metrics/history?kind=cluster&metric=${metric}&windowSeconds=900`,
    10000,
  );

  const m = metrics.data;
  const pendingApprovals = approvals.data?.items?.length ?? 0;

  if (metrics.error && !m) {
    return (
      <div>
        <PageHeader title="Dashboard" subtitle="Live state of the Bowline control plane and the infrastructure it manages." />
        <ErrorBox error={metrics.error} onRetry={() => void metrics.refetch()} />
      </div>
    );
  }

  return (
    <div>
      <PageHeader
        title="Dashboard"
        subtitle="Live cluster state, measured node usage, capacity allocation and recent control-plane activity. Every number comes from the API; nothing is simulated."
        actions={
          <>
            <Link to="/workloads" className="btn btn-primary btn-sm">
              New workload
            </Link>
            <Link to="/intelligence" className="btn btn-sm">
              Intelligence
            </Link>
          </>
        }
      />

      {!m ? (
        <Spinner />
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
            <Stat
              label="Nodes ready"
              value={`${m.nodes.ready}/${m.nodes.total}`}
              tone={m.nodes.total > 0 && m.nodes.ready === m.nodes.total ? 'green' : m.nodes.ready === 0 ? 'red' : 'amber'}
              hint={m.nodes.notReady > 0 ? `${m.nodes.notReady} not ready` : 'all reporting heartbeats'}
            />
            <Stat
              label="Workloads running"
              value={`${m.workloads.running}/${m.workloads.total}`}
              tone={m.workloads.failed > 0 || m.workloads.degraded > 0 ? 'amber' : m.workloads.total > 0 ? 'green' : 'slate'}
              hint={`${m.workloads.degraded} degraded · ${m.workloads.pending} pending · ${m.workloads.failed} failed`}
            />
            <Stat
              label="CPU allocated"
              value={fmtPct(m.nodes.cpuAllocatedPercent)}
              tone={usageTone(m.nodes.cpuAllocatedPercent)}
              hint={`${fmtCPU(m.nodes.cpuAllocatedMilli)} of ${fmtCPU(m.nodes.cpuCapacityMilli)} · used ${fmtPct(m.nodes.cpuUsedPercent)}`}
            />
            <Stat
              label="Memory allocated"
              value={fmtPct(m.nodes.memoryAllocatedPercent)}
              tone={usageTone(m.nodes.memoryAllocatedPercent)}
              hint={`used ${fmtPct(m.nodes.memoryUsedPercent)}`}
            />
            <Stat
              label="Open recommendations"
              value={m.intelligence.openRecommendations}
              tone={m.intelligence.openRecommendations > 0 ? 'cyan' : 'slate'}
              hint={`${m.intelligence.anomalies} anomalies · ${m.intelligence.bySeverity?.critical ?? 0} critical`}
            />
            <Stat
              label="Pending approvals"
              value={pendingApprovals}
              tone={pendingApprovals > 0 ? 'amber' : 'slate'}
              hint={`${m.automation?.actionsLastHour ?? 0} actions in the last hour`}
            />
          </div>

          <div className="mt-4 grid gap-4 xl:grid-cols-3">
            <Card
              className="xl:col-span-2"
              title="Cluster resource usage — last 15 minutes"
              subtitle="Average of node samples reported by agents. Usage is measured; allocation is reserved by running workloads."
              actions={
                <div className="flex gap-1">
                  <button type="button" className={`btn btn-sm ${metric === 'cpuPercent' ? 'btn-primary' : ''}`} onClick={() => setMetric('cpuPercent')}>
                    CPU
                  </button>
                  <button type="button" className={`btn btn-sm ${metric === 'memoryPercent' ? 'btn-primary' : ''}`} onClick={() => setMetric('memoryPercent')}>
                    Memory
                  </button>
                </div>
              }
            >
              {history.error ? (
                <ErrorBox error={history.error} onRetry={() => void history.refetch()} />
              ) : (
                <AreaChart points={history.data?.points ?? []} color={metric === 'cpuPercent' ? '#22d3ee' : '#a78bfa'} unit="%" />
              )}
              <div className="mt-3 grid grid-cols-2 gap-4 sm:grid-cols-4">
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">CPU used (measured)</div>
                  <div className="text-sm font-semibold text-cyan-200">{fmtPct(m.nodes.cpuUsedPercent)}</div>
                </div>
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">CPU allocated</div>
                  <div className="text-sm font-semibold text-slate-200">{fmtPct(m.nodes.cpuAllocatedPercent)}</div>
                </div>
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">Memory used (measured)</div>
                  <div className="text-sm font-semibold text-violet-200">{fmtPct(m.nodes.memoryUsedPercent)}</div>
                </div>
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">Memory allocated</div>
                  <div className="text-sm font-semibold text-slate-200">{fmtPct(m.nodes.memoryAllocatedPercent)}</div>
                </div>
              </div>
              <p className="mt-3 text-[11px] text-slate-500">
                Collected at {fmtDateTime(m.collectedAt)}. Node usage comes from /proc on each agent host; allocation is the sum of active allocation requests.
              </p>
            </Card>

            <Card title="Nodes" subtitle="Measured usage per node" actions={<Link to="/nodes" className="btn btn-sm">All nodes</Link>}>
              {nodes.error ? (
                <ErrorBox error={nodes.error} />
              ) : !nodes.data ? (
                <Spinner />
              ) : nodes.data.items.length === 0 ? (
                <Empty
                  title="No nodes registered"
                  hint="Start an agent with a join token: bowline-agent --server <url> --token <join-token> --name <node>. The join token is in <data-dir>/join-token on the server."
                />
              ) : (
                <ul className="flex flex-col gap-4">
                  {nodes.data.items.map((n) => {
                    const cpu = n.status.usage?.cpuPercent ?? 0;
                    const mem = n.status.usage?.memoryPercent ?? 0;
                    const allocCpu = n.status.capacity?.cpuMilli ? ((n.status.allocated?.cpuMilli ?? 0) / n.status.capacity.cpuMilli) * 100 : 0;
                    return (
                      <li key={n.metadata.name}>
                        <div className="mb-1 flex items-center justify-between gap-2">
                          <Link to="/nodes" className="text-sm font-medium text-slate-100 hover:text-cyan-300">
                            {n.metadata.name}
                          </Link>
                          <span className="flex items-center gap-2">
                            <PhaseBadge value={n.status.phase} />
                            {n.spec.unschedulable && <Badge tone="amber">cordoned</Badge>}
                          </span>
                        </div>
                        <ProgressBar label={`CPU used ${fmtPct(cpu)} · allocated ${fmtPct(allocCpu)}`} value={cpu} tone={usageTone(cpu)} />
                        <div className="mt-2">
                          <ProgressBar label={`Memory used ${fmtPct(mem)}`} value={mem} tone={usageTone(mem)} />
                        </div>
                        <div className="mt-1.5 text-[11px] text-slate-500">
                          {fmtCPU(n.status.capacity?.cpuMilli)} · {fmtBytes(n.status.capacity?.memoryBytes)} — {n.status.allocationCount ?? 0} allocations · heartbeat {timeAgo(n.status.heartbeatAt)}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </Card>
          </div>

          <div className="mt-4 grid gap-4 xl:grid-cols-3">
            <Card className="xl:col-span-2" title="Workloads" actions={<Link to="/workloads" className="btn btn-sm">Manage workloads</Link>} bodyClass="">
              {!workloads.data ? (
                <div className="p-4"><Spinner /></div>
              ) : workloads.data.items.length === 0 ? (
                <div className="p-4">
                  <Empty title="No workloads yet" hint="Create a workload from the Workloads page. The process runtime needs no Docker daemon; docker workloads require a reachable Docker daemon on a node." />
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Name</th>
                        <th>Phase</th>
                        <th>Runtime</th>
                        <th>Replicas</th>
                        <th>Restarts</th>
                        <th>Message</th>
                      </tr>
                    </thead>
                    <tbody>
                      {workloads.data.items.slice(0, 8).map((w) => (
                        <tr key={w.metadata.name}>
                          <td>
                            <Link to={`/workloads/${w.metadata.namespace}/${w.metadata.name}`} className="font-medium text-cyan-300 hover:underline">
                              {w.metadata.name}
                            </Link>
                          </td>
                          <td><PhaseBadge value={w.status.phase} /></td>
                          <td className="mono">{w.spec.runtime}</td>
                          <td className="tabular-nums">{w.status.readyReplicas ?? 0}/{w.spec.replicas}</td>
                          <td className="tabular-nums">{w.status.restartsTotal ?? 0}</td>
                          <td className="max-w-[320px] truncate text-xs text-slate-400" title={w.status.message}>{w.status.message ?? '—'}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Card>

            <Card title="Recent events" actions={<Link to="/events" className="btn btn-sm">All events</Link>} bodyClass="">
              {!events.data ? (
                <div className="p-4"><Spinner /></div>
              ) : events.data.items.length === 0 ? (
                <div className="p-4"><Empty title="No events yet" /></div>
              ) : (
                <ul className="divide-y divide-ink-800/80">
                  {events.data.items.map((e) => (
                    <li key={e.id} className="px-4 py-2.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-xs font-medium text-slate-200">{e.reason}</span>
                        <span className="text-[10px] text-slate-500">{timeAgo(e.timestamp)}</span>
                      </div>
                      <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-slate-500">
                        <PhaseBadge value={e.severity} />
                        <span className="mono">{e.kind}/{e.name}</span>
                      </div>
                      <p className="mt-1 line-clamp-2 text-xs text-slate-400">{e.message}</p>
                    </li>
                  ))}
                </ul>
              )}
            </Card>
          </div>

          <div className="mt-4 grid gap-4 lg:grid-cols-2">
            <Card title="Top open recommendations" subtitle="Produced by the intelligence engine from observed metrics" actions={<Link to="/recommendations" className="btn btn-sm">All recommendations</Link>}>
              {!recs.data ? (
                <Spinner />
              ) : recs.data.items.length === 0 ? (
                <Empty title="No open recommendations" hint="The intelligence engine refreshes every 10 seconds and writes recommendations when it observes risks, anomalies, fragmentation or forecast issues." />
              ) : (
                <ul className="flex flex-col gap-3">
                  {recs.data.items.slice(0, 4).map((r) => (
                    <li key={r.metadata.name} className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <PhaseBadge value={r.spec.severity} />
                        <Badge tone="cyan">{r.spec.kind}</Badge>
                        <span className="text-sm font-medium text-slate-100">{r.spec.title}</span>
                      </div>
                      <p className="mt-1 text-xs text-slate-400">{r.spec.summary}</p>
                    </li>
                  ))}
                </ul>
              )}
            </Card>
            <Card title="Allocation phases" subtitle="Every replica of every workload is tracked as an allocation">
              {m.allocations.total === 0 ? (
                <Empty title="No allocations" hint="Allocations are created by the workload controller when a workload has replicas." />
              ) : (
                <div className="flex flex-col gap-3">
                  {Object.entries(m.allocations.byPhase).map(([phase, count]) => (
                    <div key={phase} className="flex items-center justify-between gap-3">
                      <PhaseBadge value={phase} />
                      <div className="flex-1">
                        <ProgressBar value={(count / Math.max(1, m.allocations.total)) * 100} tone={phase === 'Running' ? 'green' : phase === 'Failed' || phase === 'Lost' ? 'red' : 'amber'} />
                      </div>
                      <span className="w-8 text-right text-sm tabular-nums text-slate-200">{count}</span>
                    </div>
                  ))}
                  <div className="mt-1 text-[11px] text-slate-500">{m.allocations.total} allocations in total · {m.scheduler.pendingAllocations} waiting for placement</div>
                </div>
              )}
            </Card>
          </div>
        </>
      )}
    </div>
  );
}
