import { useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { api, type Workload } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, Field, JsonBlock, PageHeader, Spinner, Tabs, useToast } from '../components/ui';
import { fmtDateTime, timeAgo } from '../format';

interface PolicyDescription {
  strategies: { name: string; description: string }[];
  filters: string[];
  weights: Record<string, Record<string, number>>;
  tieBreak: string;
}

interface Candidate {
  node: string;
  filtered: boolean;
  filterReason?: string;
  score: number;
  breakdown?: Record<string, number>;
}

interface ExplainResult {
  workload: string;
  namespace: string;
  allocation: string;
  replica: number;
  simulated: boolean;
  scheduled: boolean;
  node?: string;
  reason: string;
  strategy: string;
  candidates: Candidate[];
  durationUsec: number;
  note?: string;
}

interface Placement {
  replica: number;
  node?: string;
  scheduled: boolean;
  reason: string;
  candidates?: Candidate[];
}

interface SimulateResult {
  workload: string;
  namespace: string;
  runtime: string;
  simulated: boolean;
  replicasRequested: number;
  placed: number;
  unscheduled: number;
  placements: Placement[];
  excludedNodes?: string[];
  durationUsec: number;
  note: string;
}

interface Decision {
  metadata: { name: string; namespace?: string; updatedAt?: string; createdAt?: string };
  spec: {
    allocation: string;
    workload: string;
    namespace: string;
    replica: number;
    node?: string;
    scheduled: boolean;
    reason?: string;
    strategy?: string;
    candidates?: Candidate[];
    durationUsec?: number;
  };
}

function CandidateTable({ candidates }: { candidates: Candidate[] }) {
  if (!candidates || candidates.length === 0) return <Empty title="No candidates" hint="There are no nodes registered in the cluster." />;
  return (
    <div className="overflow-x-auto">
      <table className="table-base">
        <thead>
          <tr>
            <th>Node</th>
            <th>Feasible</th>
            <th>Filter reason</th>
            <th className="text-right">Score</th>
            <th>Score breakdown</th>
          </tr>
        </thead>
        <tbody>
          {candidates.map((c) => (
            <tr key={c.node}>
              <td className="font-medium text-slate-200">{c.node}</td>
              <td>{c.filtered ? <Badge tone="red">filtered</Badge> : <Badge tone="green">feasible</Badge>}</td>
              <td className="max-w-[260px] text-xs text-slate-400">{c.filterReason || '—'}</td>
              <td className="text-right font-semibold tabular-nums text-cyan-200">{c.score.toFixed(2)}</td>
              <td>
                {c.breakdown ? (
                  <div className="flex flex-wrap gap-1.5">
                    {Object.entries(c.breakdown).map(([k, v]) => (
                      <span key={k} className="badge badge-slate" title={k}>
                        {k.replace(/([A-Z])/g, ' $1').toLowerCase()}: <span className="tabular-nums text-slate-200">{typeof v === 'number' ? v.toFixed(1) : String(v)}</span>
                      </span>
                    ))}
                  </div>
                ) : (
                  '—'
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function Scheduling() {
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const [tab, setTab] = useState('decisions');
  const policy = useApi<{ policy: PolicyDescription; description: string }>(['scheduler', 'policy'], '/api/v1/scheduler/policy');
  const workloads = useApi<{ items: Workload[] }>(['workloads'], '/api/v1/workloads', 10000);
  const decisions = useApi<{ items: Decision[] }>(['scheduler', 'decisions'], '/api/v1/scheduler/decisions', 5000);
  const [explainTarget, setExplainTarget] = useState(params.get('workload') ?? '');
  const [explainResult, setExplainResult] = useState<ExplainResult | null>(null);
  const [explainBusy, setExplainBusy] = useState(false);
  const [simTarget, setSimTarget] = useState('');
  const [simReplicas, setSimReplicas] = useState('1');
  const [simExclude, setSimExclude] = useState('');
  const [simResult, setSimResult] = useState<SimulateResult | null>(null);
  const [simBusy, setSimBusy] = useState(false);

  const wlList = useMemo(() => workloads.data?.items ?? [], [workloads.data]);

  useEffect(() => {
    if (!explainTarget && wlList.length > 0) setExplainTarget(`${wlList[0].metadata.namespace}/${wlList[0].metadata.name}`);
  }, [wlList, explainTarget]);
  useEffect(() => {
    if (params.get('workload')) setTab('explain');
  }, [params]);

  const runExplain = async () => {
    if (!explainTarget) return;
    const [ns, name] = explainTarget.includes('/') ? explainTarget.split('/') : ['default', explainTarget];
    setExplainBusy(true);
    try {
      const res = await api<ExplainResult>(`/api/v1/scheduler/explain?namespace=${encodeURIComponent(ns)}&workload=${encodeURIComponent(name)}`);
      setExplainResult(res);
      setTab('explain');
      const next = new URLSearchParams(params);
      next.set('workload', explainTarget);
      setParams(next, { replace: true });
    } catch (err) {
      toast.err(err);
    } finally {
      setExplainBusy(false);
    }
  };

  const runSimulate = async () => {
    if (!simTarget) {
      toast.err(new Error('Choose a workload to simulate.'));
      return;
    }
    const [ns, name] = simTarget.includes('/') ? simTarget.split('/') : ['default', simTarget];
    const replicas = Number(simReplicas);
    if (!Number.isInteger(replicas) || replicas < 1 || replicas > 50) {
      toast.err(new Error('Replicas to simulate must be between 1 and 50.'));
      return;
    }
    setSimBusy(true);
    try {
      const res = await api<SimulateResult>('/api/v1/scheduler/simulate', {
        method: 'POST',
        body: {
          namespace: ns,
          name,
          replicas,
          excludeNodes: simExclude.split(',').map((s) => s.trim()).filter(Boolean),
        },
      });
      setSimResult(res);
    } catch (err) {
      toast.err(err);
    } finally {
      setSimBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title="Scheduling"
        subtitle="The scheduler is deterministic: hard filters remove infeasible nodes, then fixed strategy weights score the rest. Every decision is persisted with per-node candidates, scores and filter reasons."
      />
      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'decisions', label: 'Decisions', badge: decisions.data?.items.length },
          { id: 'explain', label: 'Explain placement' },
          { id: 'simulate', label: 'What-if simulation' },
          { id: 'policy', label: 'Policy & weights' },
        ]}
      />

      {tab === 'decisions' && (
        <div className="flex flex-col gap-4">
          {decisions.error && <ErrorBox error={decisions.error} onRetry={() => void decisions.refetch()} />}
          {!decisions.data ? (
            <Spinner />
          ) : decisions.data.items.length === 0 ? (
            <Empty title="No scheduling decisions yet" hint="A decision is recorded each time the scheduler places an allocation." />
          ) : (
            <Card bodyClass="">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Updated</th>
                      <th>Allocation</th>
                      <th>Workload</th>
                      <th>Node</th>
                      <th>Scheduled</th>
                      <th>Strategy</th>
                      <th>Reason</th>
                    </tr>
                  </thead>
                  <tbody>
                    {[...decisions.data.items].reverse().slice(0, 200).map((d) => (
                      <tr key={d.metadata.name}>
                        <td className="whitespace-nowrap text-xs text-slate-400" title={fmtDateTime(d.metadata.updatedAt)}>
                          {timeAgo(d.metadata.updatedAt)}
                        </td>
                        <td className="mono text-cyan-300/90">{d.spec.allocation}</td>
                        <td>
                          <Link to={`/workloads/${d.spec.namespace}/${d.spec.workload}`} className="text-slate-200 hover:text-cyan-300 hover:underline">
                            {d.spec.workload}
                          </Link>
                        </td>
                        <td className="text-slate-300">{d.spec.node || '—'}</td>
                        <td>{d.spec.scheduled ? <Badge tone="green">yes</Badge> : <Badge tone="red">no</Badge>}</td>
                        <td className="mono text-xs">{d.spec.strategy || '—'}</td>
                        <td className="max-w-[420px] text-xs text-slate-400" title={d.spec.reason}>
                          {d.spec.reason || '—'}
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

      {tab === 'explain' && (
        <div className="flex flex-col gap-4">
          <Card title="Explain the next placement" subtitle="Evaluates where the next pending (or a hypothetical next) replica would go, without changing anything.">
            <div className="flex flex-wrap items-end gap-3">
              <Field label="Workload" className="min-w-[220px]">
                <select className="input" value={explainTarget} onChange={(e) => setExplainTarget(e.target.value)}>
                  {wlList.length === 0 && <option value="">No workloads</option>}
                  {wlList.map((w) => (
                    <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                      {w.metadata.namespace}/{w.metadata.name}
                    </option>
                  ))}
                </select>
              </Field>
              <button type="button" className="btn btn-primary" disabled={explainBusy || !explainTarget} onClick={() => void runExplain()}>
                {explainBusy ? 'Evaluating…' : 'Explain'}
              </button>
            </div>
          </Card>
          {explainResult && (
            <Card
              title={
                <span className="flex flex-wrap items-center gap-2">
                  Result for {explainResult.namespace}/{explainResult.workload} <Badge tone={explainResult.scheduled ? 'green' : 'red'}>{explainResult.scheduled ? `would place on ${explainResult.node}` : 'no feasible node'}</Badge>
                  <Badge tone="slate">strategy {explainResult.strategy}</Badge>
                  {explainResult.simulated && <Badge tone="violet">hypothetical replica</Badge>}
                </span>
              }
              subtitle={`${explainResult.reason} · evaluated in ${explainResult.durationUsec}µs`}
            >
              {explainResult.note && <p className="mb-3 text-xs text-slate-500">{explainResult.note}</p>}
              <CandidateTable candidates={explainResult.candidates} />
            </Card>
          )}
        </div>
      )}

      {tab === 'simulate' && (
        <div className="flex flex-col gap-4">
          <Card title="What-if simulation" subtitle="Places additional replicas of a workload on top of the current cluster state without creating allocations or changing nodes.">
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <Field label="Workload">
                <select className="input" value={simTarget} onChange={(e) => setSimTarget(e.target.value)}>
                  <option value="">Select a workload…</option>
                  {wlList.map((w) => (
                    <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                      {w.metadata.namespace}/{w.metadata.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Additional replicas">
                <input className="input" type="number" min={1} max={50} value={simReplicas} onChange={(e) => setSimReplicas(e.target.value)} />
              </Field>
              <Field label="Exclude nodes" hint="Comma-separated node names treated as unavailable.">
                <input className="input mono" placeholder="node-2,node-3" value={simExclude} onChange={(e) => setSimExclude(e.target.value)} />
              </Field>
              <div className="flex items-end">
                <button type="button" className="btn btn-primary" disabled={simBusy} onClick={() => void runSimulate()}>
                  {simBusy ? 'Simulating…' : 'Run simulation'}
                </button>
              </div>
            </div>
          </Card>
          {simResult && (
            <Card
              title={`Simulation: +${simResult.replicasRequested} replicas of ${simResult.workload}`}
              subtitle={simResult.note}
              actions={
                <span className="flex flex-wrap gap-1.5">
                  <Badge tone="green">{simResult.placed} placed</Badge>
                  <Badge tone={simResult.unscheduled > 0 ? 'red' : 'slate'}>{simResult.unscheduled} unscheduled</Badge>
                  <Badge tone="slate">{simResult.durationUsec}µs</Badge>
                </span>
              }
            >
              <div className="flex flex-col gap-4">
                {simResult.placements.map((p) => (
                  <div key={p.replica} className="rounded-lg border border-ink-700/60 bg-ink-950/40 p-3">
                    <div className="mb-2 flex flex-wrap items-center gap-2 text-sm">
                      <span className="mono text-slate-300">replica {p.replica}</span>
                      {p.scheduled ? <Badge tone="green">placed on {p.node}</Badge> : <Badge tone="red">unscheduled</Badge>}
                      <span className="text-xs text-slate-400">{p.reason}</span>
                    </div>
                    {p.candidates && p.candidates.length > 0 && <CandidateTable candidates={p.candidates} />}
                  </div>
                ))}
              </div>
            </Card>
          )}
        </div>
      )}

      {tab === 'policy' && (
        <div className="flex flex-col gap-4">
          {policy.error ? (
            <ErrorBox error={policy.error} onRetry={() => void policy.refetch()} />
          ) : !policy.data ? (
            <Spinner />
          ) : (
            <>
              <Card title="How placement is decided" subtitle={policy.data.description}>
                <div className="flex flex-col gap-4">
                  <div>
                    <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Hard filters (in order)</h3>
                    <ol className="list-decimal space-y-1 pl-5 text-sm text-slate-300">
                      {policy.data.policy.filters.map((f) => (
                        <li key={f}>{f}</li>
                      ))}
                    </ol>
                  </div>
                  <div>
                    <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Strategies</h3>
                    <div className="grid gap-3 sm:grid-cols-2">
                      {policy.data.policy.strategies.map((s) => (
                        <div key={s.name} className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-3">
                          <div className="mb-1 flex items-center gap-2">
                            <Badge tone={s.name === 'balanced' ? 'cyan' : 'violet'}>{s.name}</Badge>
                            <span className="text-xs text-slate-500">{s.name === 'balanced' ? 'default' : 'opt-in per workload'}</span>
                          </div>
                          <p className="text-sm text-slate-300">{s.description}</p>
                          <div className="mt-2 flex flex-wrap gap-1.5">
                            {Object.entries(policy.data.policy.weights[s.name] ?? {}).map(([k, v]) => (
                              <span key={k} className="badge badge-slate">
                                {k}: <span className="tabular-nums text-slate-200">{(v * 100).toFixed(0)}%</span>
                              </span>
                            ))}
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                  <div>
                    <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Tie break</h3>
                    <p className="text-sm text-slate-300">{policy.data.policy.tieBreak}</p>
                  </div>
                  <div>
                    <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Predictive reservation</h3>
                    <p className="text-xs text-slate-400">
                      The scheduler also uses the intelligence engine's per-workload demand forecast (95th percentile of observed usage × 1.1) as a predicted reservation while
                      scoring nodes, so bursty workloads are steered away from nodes that are already saturated. Per-workload strategy and priority are set in the workload spec.
                    </p>
                  </div>
                </div>
              </Card>
              <Card title="Raw policy" subtitle="Exactly what GET /api/v1/scheduler/policy returns.">
                <JsonBlock value={policy.data.policy} maxHeight="360px" />
              </Card>
            </>
          )}
        </div>
      )}
    </div>
  );
}
