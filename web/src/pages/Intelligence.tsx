import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, type Workload } from '../api';
import { useApi } from '../hooks';
import { HypothesisList, RiskReportView, type HypothesisItem, type RiskReport } from '../components/Decision';
import { Badge, Card, Empty, ErrorBox, Field, JsonBlock, PageHeader, PhaseBadge, ProgressBar, Spinner, Stat, Tabs, useToast, usageTone } from '../components/ui';
import { fmtBytes, fmtCPU, fmtDateTime, fmtPct, parseCPU, parseMemory } from '../format';

interface Trend {
  slopePerSample: number;
  perMinute: number;
  r2: number;
  samples: number;
}

interface NodeForecast {
  node: string;
  samples: number;
  sampleIntervalSeconds?: number;
  cpuPercentNow: number;
  cpuTrend?: Trend;
  memoryPercentNow: number;
  memoryTrend?: Trend;
  cpuConfidence?: number;
  memoryConfidence?: number;
  cpuExhaustionAt?: string;
  memoryExhaustionAt?: string;
  note?: string;
}

interface ClusterForecast {
  samples: number;
  cpuPercentNow?: number;
  memoryPercentNow?: number;
  cpuTrend?: Trend;
  memoryTrend?: Trend;
  cpuExhaustionAt?: string;
  memoryExhaustionAt?: string;
  confidence?: number;
  note?: string;
}

interface Assessment {
  generatedAt: string;
  refreshIntervalSeconds: number;
  lastDurationMs: number;
  lastError?: string;
  nodeForecasts: NodeForecast[];
  anomalies: Anomaly[];
  fragmentation: FragmentationSummary;
  workloadDemand: WorkloadDemand[];
  clusterForecast: ClusterForecast;
  recommendationCount: number;
}

interface AssessmentResponse {
  assessment: Assessment;
  recommendations?: { open: number; bySeverity: Record<string, number>; byKind: Record<string, number> };
  disclaimer?: string;
}

interface Anomaly {
  kind: string;
  name: string;
  namespace?: string;
  metric: string;
  value: number;
  median: number;
  zScore: number;
  timestamp: string;
  detail: string;
}

interface WorkloadDemand {
  namespace: string;
  workload: string;
  requestCpuMilli: number;
  requestMemoryBytes?: number;
  observedCpuMilli?: number;
  observedMemoryBytes?: number;
  samples?: number;
  note?: string;
}

interface FragmentationSummary {
  unit: { cpuMilli: number; memoryBytes: number };
  readyNodes: number;
  totalFreeCpuMilli: number;
  totalFreeMemoryBytes: number;
  strandedCpuMilli: number;
  strandedMemoryBytes: number;
  strandedCpuPercent: number;
  strandedMemoryPercent: number;
  fragmentedNodes: number;
  underutilizedNodes: number;
  idleNodesWithCapacity: number;
}

interface NodeFragmentation {
  node: string;
  ready: boolean;
  allocatable: { cpuMilli: number; memoryBytes: number };
  allocated: { cpuMilli: number; memoryBytes: number };
  free: { cpuMilli: number; memoryBytes: number };
  cpuStrandedMilli: number;
  memoryStrandedBytes: number;
  fragmented: boolean;
  cpuUsagePercent?: number;
  memoryUsagePercent?: number;
}

interface FragmentationResponse {
  report: FragmentationSummary & { nodes: NodeFragmentation[] };
  method: string;
  uncertainty: string;
}

interface ForecastResponse {
  generatedAt: string;
  method: string;
  nodeForecasts: NodeForecast[];
  clusterForecast: ClusterForecast;
}

interface AnomaliesResponse {
  generatedAt: string;
  items: Anomaly[];
  method: string;
  uncertainty: string;
}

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

interface TwinChangeDraft {
  op: string;
  name: string;
  cpu: string;
  memory: string;
  replicas: string;
  template: string;
}

interface TwinResult {
  simulatedAt: string;
  applied: boolean;
  changes: string[];
  placement: { allocation: string; workload: string; namespace: string; node?: string; scheduled: boolean; created: boolean; reason: string }[];
  nodes: { node: string; simulated: boolean; phase: string; cpuCapacityMilli: number; cpuAllocatedMilli: number; memoryCapacityBytes: number; memoryAllocatedBytes: number; cpuAllocatedPercent: number; memoryAllocatedPercent: number; allocations: number; change?: string }[];
  before: Record<string, number>;
  after: Record<string, number>;
  summary: { placed: number; unscheduled: number; createdAllocations: number; removedAllocations: number; evictedAllocations: number; warnings?: string[] };
  assumptions: string[];
  uncertainty: string;
}

const EMPTY_TWIN: TwinChangeDraft = { op: 'add-node', name: '', cpu: '2000m', memory: '2Gi', replicas: '1', template: '' };

export default function Intelligence() {
  const toast = useToast();
  const [tab, setTab] = useState('assessment');
  const assessment = useApi<AssessmentResponse>(['intelligence', 'assessment'], '/api/v1/intelligence/assessment', 10000);
  const forecast = useApi<ForecastResponse>(['intelligence', 'forecast'], tab === 'forecast' ? '/api/v1/intelligence/forecast' : null, 15000);
  const anomalies = useApi<AnomaliesResponse>(['intelligence', 'anomalies'], tab === 'anomalies' ? '/api/v1/intelligence/anomalies' : null, 10000);
  const fragmentation = useApi<FragmentationResponse>(['intelligence', 'fragmentation'], tab === 'fragmentation' ? '/api/v1/intelligence/fragmentation' : null, 15000);
  const workloads = useApi<{ items: Workload[] }>(['workloads'], '/api/v1/workloads', 15000);

  return (
    <div>
      <PageHeader
        title="Infrastructure Intelligence"
        subtitle="A local, deterministic analysis engine: linear-trend forecasts, robust z-score anomaly detection, fragmentation analysis, deployment risk scoring, failure diagnosis and a digital twin. No external AI service is used; every output lists its method, evidence, confidence and uncertainty."
        actions={
          assessment.data?.assessment ? (
            <span className="text-xs text-slate-500">
              refreshed {fmtDateTime(assessment.data.assessment.generatedAt)} · {assessment.data.assessment.lastDurationMs.toFixed(1)}ms
            </span>
          ) : undefined
        }
      />
      {assessment.data?.assessment?.lastError && (
        <div className="mb-4 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">Last refresh error: {assessment.data?.assessment?.lastError}</div>
      )}
      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'assessment', label: 'Assessment' },
          { id: 'forecast', label: 'Forecasts' },
          { id: 'anomalies', label: 'Anomalies', badge: assessment.data?.assessment?.anomalies?.length },
          { id: 'fragmentation', label: 'Fragmentation' },
          { id: 'risk', label: 'Risk analyzer' },
          { id: 'twin', label: 'Digital twin' },
          { id: 'incidents', label: 'Incidents' },
        ]}
      />

      {tab === 'assessment' && <AssessmentTab assessment={assessment} />}
      {tab === 'forecast' && <ForecastTab forecast={forecast} />}
      {tab === 'anomalies' && <AnomaliesTab anomalies={anomalies} />}
      {tab === 'fragmentation' && <FragmentationTab fragmentation={fragmentation} />}
      {tab === 'risk' && <RiskTab workloads={workloads.data?.items ?? []} />}
      {tab === 'twin' && <TwinTab workloads={workloads.data?.items ?? []} onError={(e) => toast.err(e)} />}
      {tab === 'incidents' && <IncidentsTab workloads={workloads.data?.items ?? []} />}
    </div>
  );
}

function TrendBadge({ trend, label }: { trend?: Trend; label: string }) {
  if (!trend) return null;
  const dir = trend.perMinute > 0.05 ? 'rising' : trend.perMinute < -0.05 ? 'falling' : 'flat';
  const tone = dir === 'rising' ? 'amber' : 'slate';
  return (
    <Badge tone={tone} title={`Least-squares slope over ${trend.samples} samples; R² = ${trend.r2.toFixed(2)}`}>
      {label} {dir} {trend.perMinute >= 0 ? '+' : ''}
      {trend.perMinute.toFixed(2)}%/min · R² {trend.r2.toFixed(2)}
    </Badge>
  );
}

function AssessmentTab({ assessment }: { assessment: ReturnType<typeof useApi<AssessmentResponse>> }) {
  if (assessment.error) return <ErrorBox error={assessment.error} onRetry={() => void assessment.refetch()} />;
  if (!assessment.data?.assessment) return <Spinner />;
  const a = assessment.data.assessment;
  const frag = a.fragmentation;
  const cf = a.clusterForecast;
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">
        <Stat label="Engine refresh" value={`${a.refreshIntervalSeconds.toFixed(0)}s`} hint={`last run ${a.lastDurationMs.toFixed(1)} ms`} />
        <Stat label="Recommendations" value={a.recommendationCount} tone="cyan" hint={<Link to="/recommendations" className="text-cyan-300 hover:underline">open recommendations</Link>} />
        <Stat label="Anomalies" value={a.anomalies.length} tone={a.anomalies.length > 0 ? 'amber' : 'slate'} hint="robust z-score |z| ≥ 4" />
        <Stat
          label="Stranded CPU"
          value={fmtPct(frag?.strandedCpuPercent ?? 0)}
          tone={(frag?.strandedCpuPercent ?? 0) >= 25 ? 'amber' : 'cyan'}
          hint={`${fmtCPU(frag?.strandedCpuMilli ?? 0)} free but unusable for unit ${fmtCPU(frag?.unit?.cpuMilli ?? 0)} / ${fmtBytes(frag?.unit?.memoryBytes ?? 0)}`}
        />
        <Stat
          label="Fragmented nodes"
          value={`${frag?.fragmentedNodes ?? 0}/${frag?.readyNodes ?? 0}`}
          tone={(frag?.fragmentedNodes ?? 0) > 0 ? 'amber' : 'green'}
          hint={`${frag?.underutilizedNodes ?? 0} underutilized · ${frag?.idleNodesWithCapacity ?? 0} idle`}
        />
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <Card title="Cluster forecast" subtitle={cf?.note || 'Cluster-wide usage trend from pooled node samples.'}>
          {!cf || cf.samples === 0 ? (
            <Empty title="Not enough samples yet" hint="The agent reports node samples every couple of seconds; a cluster forecast appears after a few samples (30s buckets over 30 minutes)." />
          ) : (
            <div className="flex flex-col gap-3">
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">CPU now</div>
                  <div className="text-xl font-semibold text-cyan-200">{fmtPct(cf.cpuPercentNow)}</div>
                </div>
                <div>
                  <div className="text-[11px] uppercase tracking-wider text-slate-500">Memory now</div>
                  <div className="text-xl font-semibold text-violet-200">{fmtPct(cf.memoryPercentNow)}</div>
                </div>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <TrendBadge trend={cf.cpuTrend} label="CPU" />
                <TrendBadge trend={cf.memoryTrend} label="Memory" />
                {cf.confidence !== undefined && <Badge tone="slate">confidence {fmtPct(cf.confidence * 100, 0)}</Badge>}
              </div>
              {(cf.cpuExhaustionAt || cf.memoryExhaustionAt) && (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">
                  Projected exhaustion: {cf.cpuExhaustionAt ? `CPU around ${fmtDateTime(cf.cpuExhaustionAt)}` : ''} {cf.memoryExhaustionAt ? `memory around ${fmtDateTime(cf.memoryExhaustionAt)}` : ''}
                </div>
              )}
            </div>
          )}
        </Card>

        <Card title="Workload demand (feeds predictive scheduling)" subtitle="95th percentile observed usage × 1.1 per replica; the scheduler reserves this while scoring nodes." bodyClass="">
          {a.workloadDemand.length === 0 ? (
            <div className="p-4">
              <Empty title="No usage history for workloads yet" hint="Demand forecasts appear once allocations have reported several usage samples." />
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="table-base">
                <thead>
                  <tr>
                    <th>Workload</th>
                    <th className="text-right">Requested CPU</th>
                    <th className="text-right">Observed p95 × 1.1</th>
                    <th className="text-right">Requested mem</th>
                    <th className="text-right">Samples</th>
                  </tr>
                </thead>
                <tbody>
                  {a.workloadDemand.map((d) => (
                    <tr key={`${d.namespace}/${d.workload}`}>
                      <td>
                        <Link to={`/workloads/${d.namespace}/${d.workload}`} className="text-cyan-300 hover:underline">
                          {d.workload}
                        </Link>
                      </td>
                      <td className="text-right tabular-nums">{fmtCPU(d.requestCpuMilli)}</td>
                      <td className="text-right tabular-nums text-amber-200">{d.observedCpuMilli ? fmtCPU(d.observedCpuMilli) : '—'}</td>
                      <td className="text-right tabular-nums">{d.requestMemoryBytes ? fmtBytes(d.requestMemoryBytes) : '—'}</td>
                      <td className="text-right tabular-nums">{d.samples ?? '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>

      <Card title="Node forecasts" bodyClass="">
        {a.nodeForecasts.length === 0 ? (
          <div className="p-4">
            <Empty title="No node forecasts yet" hint="Register an agent so the engine can collect node usage samples." />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Node</th>
                  <th className="text-right">Samples</th>
                  <th className="text-right">CPU now</th>
                  <th>CPU trend</th>
                  <th className="text-right">Memory now</th>
                  <th>Memory trend</th>
                  <th>Projected exhaustion</th>
                </tr>
              </thead>
              <tbody>
                {a.nodeForecasts.map((f) => (
                  <tr key={f.node}>
                    <td className="font-medium text-slate-200">{f.node}</td>
                    <td className="text-right tabular-nums">{f.samples}</td>
                    <td className="text-right tabular-nums text-cyan-200">{fmtPct(f.cpuPercentNow)}</td>
                    <td>
                      <TrendBadge trend={f.cpuTrend} label="" />
                    </td>
                    <td className="text-right tabular-nums text-violet-200">{fmtPct(f.memoryPercentNow)}</td>
                    <td>
                      <TrendBadge trend={f.memoryTrend} label="" />
                    </td>
                    <td className="text-xs text-slate-400">
                      {f.cpuExhaustionAt ? `CPU ${fmtDateTime(f.cpuExhaustionAt)}` : '—'}
                      {f.memoryExhaustionAt ? ` · memory ${fmtDateTime(f.memoryExhaustionAt)}` : ''}
                      {!f.cpuExhaustionAt && !f.memoryExhaustionAt ? (f.note || 'no trend-based projection') : ''}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <p className="px-4 pb-4 text-[11px] text-slate-500">
          Exhaustion is projected only when the linear trend is rising with R² ≥ 0.3; otherwise it is reported as not projected. Short histories give low confidence.
        </p>
      </Card>
    </div>
  );
}

function ForecastTab({ forecast }: { forecast: ReturnType<typeof useApi<ForecastResponse>> }) {
  if (forecast.error) return <ErrorBox error={forecast.error} onRetry={() => void forecast.refetch()} />;
  if (!forecast.data) return <Spinner />;
  const f = forecast.data;
  return (
    <div className="flex flex-col gap-4">
      <Card title="Method" subtitle={f.method}>
        <p className="text-xs text-slate-500">Generated at {fmtDateTime(f.generatedAt)}. Forecasts are statistical projections from the linear trend of recent samples, not black-box predictions.</p>
      </Card>
      <Card title="Cluster" subtitle={f.clusterForecast.note || 'Pooled cluster usage.'}>
        {f.clusterForecast.samples === 0 ? (
          <Empty title="Not enough samples for a cluster forecast yet" hint="At least two 30-second buckets are needed." />
        ) : (
          <div className="flex flex-wrap items-center gap-3">
            <Badge tone="cyan">CPU now {fmtPct(f.clusterForecast.cpuPercentNow)}</Badge>
            <TrendBadge trend={f.clusterForecast.cpuTrend} label="CPU" />
            <Badge tone="violet">Memory now {fmtPct(f.clusterForecast.memoryPercentNow)}</Badge>
            <TrendBadge trend={f.clusterForecast.memoryTrend} label="Memory" />
            <Badge tone="slate">confidence {fmtPct((f.clusterForecast.confidence ?? 0) * 100, 0)}</Badge>
            {f.clusterForecast.cpuExhaustionAt && <Badge tone="amber">CPU exhaustion ~{fmtDateTime(f.clusterForecast.cpuExhaustionAt)}</Badge>}
            {f.clusterForecast.memoryExhaustionAt && <Badge tone="amber">memory exhaustion ~{fmtDateTime(f.clusterForecast.memoryExhaustionAt)}</Badge>}
          </div>
        )}
      </Card>
      <Card title="Nodes" bodyClass="">
        {f.nodeForecasts.length === 0 ? (
          <div className="p-4"><Empty title="No node data" /></div>
        ) : (
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Node</th>
                  <th className="text-right">Samples</th>
                  <th className="text-right">Interval</th>
                  <th className="text-right">CPU now</th>
                  <th>CPU trend</th>
                  <th className="text-right">Memory now</th>
                  <th>Memory trend</th>
                  <th>Exhaustion</th>
                </tr>
              </thead>
              <tbody>
                {f.nodeForecasts.map((n) => (
                  <tr key={n.node}>
                    <td className="font-medium text-slate-200">{n.node}</td>
                    <td className="text-right tabular-nums">{n.samples}</td>
                    <td className="text-right tabular-nums text-xs text-slate-400">{n.sampleIntervalSeconds ? `${n.sampleIntervalSeconds.toFixed(1)}s` : '—'}</td>
                    <td className="text-right tabular-nums text-cyan-200">{fmtPct(n.cpuPercentNow)}</td>
                    <td><TrendBadge trend={n.cpuTrend} label="" /></td>
                    <td className="text-right tabular-nums text-violet-200">{fmtPct(n.memoryPercentNow)}</td>
                    <td><TrendBadge trend={n.memoryTrend} label="" /></td>
                    <td className="text-xs text-slate-400">
                      {n.cpuExhaustionAt || n.memoryExhaustionAt ? `${n.cpuExhaustionAt ? `CPU ${fmtDateTime(n.cpuExhaustionAt)}` : ''} ${n.memoryExhaustionAt ? `mem ${fmtDateTime(n.memoryExhaustionAt)}` : ''}` : n.note || 'not projected'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

function AnomaliesTab({ anomalies }: { anomalies: ReturnType<typeof useApi<AnomaliesResponse>> }) {
  if (anomalies.error) return <ErrorBox error={anomalies.error} onRetry={() => void anomalies.refetch()} />;
  if (!anomalies.data) return <Spinner />;
  const d = anomalies.data;
  return (
    <div className="flex flex-col gap-4">
      <Card title="Detection method" subtitle={d.method}>
        <p className="text-xs text-amber-200/80">Uncertainty: {d.uncertainty}</p>
      </Card>
      <Card title={`Detected anomalies (${d.items.length})`} bodyClass="">
        {d.items.length === 0 ? (
          <div className="p-4">
            <Empty title="No anomalies detected" hint="An anomaly requires the latest sample to be at least 4 robust standard deviations from its own recent median, plus a minimum absolute change." />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Time</th>
                  <th>Kind</th>
                  <th>Resource</th>
                  <th>Metric</th>
                  <th className="text-right">Value</th>
                  <th className="text-right">Median</th>
                  <th className="text-right">z-score</th>
                  <th>Detail</th>
                </tr>
              </thead>
              <tbody>
                {d.items.map((a, i) => (
                  <tr key={`${a.kind}-${a.name}-${a.metric}-${i}`}>
                    <td className="whitespace-nowrap text-xs text-slate-400">{fmtDateTime(a.timestamp)}</td>
                    <td className="text-xs">{a.kind}</td>
                    <td className="mono text-xs text-cyan-300/90">{a.namespace ? `${a.namespace}/${a.name}` : a.name}</td>
                    <td className="mono text-xs">{a.metric}</td>
                    <td className="text-right tabular-nums text-amber-200">{a.value.toFixed(2)}</td>
                    <td className="text-right tabular-nums">{a.median.toFixed(2)}</td>
                    <td className="text-right tabular-nums font-semibold text-rose-300">{a.zScore.toFixed(1)}</td>
                    <td className="max-w-[360px] text-xs text-slate-400">{a.detail}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

function FragmentationTab({ fragmentation }: { fragmentation: ReturnType<typeof useApi<FragmentationResponse>> }) {
  if (fragmentation.error) return <ErrorBox error={fragmentation.error} onRetry={() => void fragmentation.refetch()} />;
  if (!fragmentation.data) return <Spinner />;
  const { report, method, uncertainty } = fragmentation.data;
  return (
    <div className="flex flex-col gap-4">
      <Card title="Method" subtitle={method}>
        <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
          <Badge tone="cyan">reference unit: {fmtCPU(report.unit?.cpuMilli)} CPU · {fmtBytes(report.unit?.memoryBytes)}</Badge>
          <Badge tone="slate">{report.readyNodes} ready nodes</Badge>
          <span>Uncertainty: {uncertainty}</span>
        </div>
      </Card>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label="Free CPU" value={fmtCPU(report.totalFreeCpuMilli)} tone="cyan" />
        <Stat label="Stranded CPU" value={`${fmtCPU(report.strandedCpuMilli)} (${fmtPct(report.strandedCpuPercent)})`} tone={report.strandedCpuPercent >= 25 ? 'amber' : 'slate'} hint="free CPU that cannot be paired with enough free memory" />
        <Stat label="Free memory" value={fmtBytes(report.totalFreeMemoryBytes)} tone="violet" />
        <Stat label="Stranded memory" value={`${fmtBytes(report.strandedMemoryBytes)} (${fmtPct(report.strandedMemoryPercent)})`} tone={report.strandedMemoryPercent >= 25 ? 'amber' : 'slate'} hint="free memory that cannot be paired with enough free CPU" />
      </div>
      <Card title="Per-node capacity" bodyClass="">
        {!report.nodes || report.nodes.length === 0 ? (
          <div className="p-4"><Empty title="No ready nodes" /></div>
        ) : (
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Node</th>
                  <th>State</th>
                  <th className="text-right">Allocatable</th>
                  <th className="text-right">Allocated</th>
                  <th className="text-right">Free</th>
                  <th className="text-right">Stranded CPU</th>
                  <th className="text-right">Stranded memory</th>
                  <th>Measured usage</th>
                </tr>
              </thead>
              <tbody>
                {report.nodes.map((n) => (
                  <tr key={n.node}>
                    <td className="font-medium text-slate-200">{n.node}</td>
                    <td className="flex flex-wrap gap-1">
                      {n.fragmented ? <Badge tone="amber">fragmented</Badge> : <Badge tone="green">usable</Badge>}
                      {!n.ready && <Badge tone="red">not ready</Badge>}
                    </td>
                    <td className="text-right text-xs tabular-nums">{fmtCPU(n.allocatable.cpuMilli)} · {fmtBytes(n.allocatable.memoryBytes)}</td>
                    <td className="text-right text-xs tabular-nums">{fmtCPU(n.allocated.cpuMilli)} · {fmtBytes(n.allocated.memoryBytes)}</td>
                    <td className="text-right text-xs tabular-nums text-cyan-200">{fmtCPU(n.free.cpuMilli)} · {fmtBytes(n.free.memoryBytes)}</td>
                    <td className="text-right tabular-nums text-amber-200">{fmtCPU(n.cpuStrandedMilli)}</td>
                    <td className="text-right tabular-nums text-amber-200">{fmtBytes(n.memoryStrandedBytes)}</td>
                    <td className="w-36">
                      <div className="text-[11px] tabular-nums text-slate-400">CPU {fmtPct(n.cpuUsagePercent)} · mem {fmtPct(n.memoryUsagePercent)}</div>
                      <ProgressBar value={n.cpuUsagePercent ?? 0} tone={usageTone(n.cpuUsagePercent ?? 0)} className="mt-1" />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}

function RiskTab({ workloads }: { workloads: Workload[] }) {
  const toast = useToast();
  const [mode, setMode] = useState<'existing' | 'proposed'>('existing');
  const [target, setTarget] = useState('');
  const [report, setReport] = useState<RiskReport | null>(null);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState({ name: 'proposed-app', runtime: 'process', replicas: '2', cpu: '250m', memory: '128Mi', restart: 'Always' });

  useEffect(() => {
    if (!target && workloads.length > 0) setTarget(`${workloads[0].metadata.namespace}/${workloads[0].metadata.name}`);
  }, [workloads, target]);

  const analyzeExisting = async () => {
    if (!target) return;
    const [ns, name] = target.includes('/') ? target.split('/') : ['default', target];
    setBusy(true);
    try {
      setReport(await api<RiskReport>(`/api/v1/workloads/${encodeURIComponent(ns)}/${encodeURIComponent(name)}/risk`));
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const analyzeProposed = async () => {
    const cpu = parseCPU(form.cpu);
    const mem = parseMemory(form.memory);
    const replicas = Number(form.replicas);
    if (!form.name.trim() || !Number.isFinite(cpu) || cpu <= 0 || !Number.isFinite(mem) || mem <= 0 || !Number.isInteger(replicas) || replicas < 0) {
      toast.err(new Error('Fill in a name, non-negative replicas and positive CPU/memory quantities.'));
      return;
    }
    const res = { cpuMilli: cpu, memoryBytes: mem };
    setBusy(true);
    try {
      setReport(
        await api<RiskReport>('/api/v1/intelligence/risk', {
          method: 'POST',
          body: {
            apiVersion: 'bowline.io/v1',
            kind: 'Workload',
            metadata: { name: form.name.trim(), namespace: 'default' },
            spec: {
              runtime: form.runtime,
              replicas,
              restartPolicy: form.restart,
              resources: { requests: res, limits: res },
              image: form.runtime === 'docker' ? 'nginx:latest' : undefined,
              command: form.runtime === 'process' ? ['sleep', '3600'] : undefined,
            },
          },
        }),
      );
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Card title="Deployment risk analyzer" subtitle="Scores placement risk from replica colocation, eligible capacity, fragmentation, recent failures and node health. Deterministic heuristics; higher score means riskier.">
        <div className="mb-4 flex gap-1">
          <button type="button" className={`btn btn-sm ${mode === 'existing' ? 'btn-primary' : ''}`} onClick={() => setMode('existing')}>
            Existing workload
          </button>
          <button type="button" className={`btn btn-sm ${mode === 'proposed' ? 'btn-primary' : ''}`} onClick={() => setMode('proposed')}>
            Proposed manifest
          </button>
        </div>
        {mode === 'existing' ? (
          <div className="flex flex-wrap items-end gap-3">
            <Field label="Workload" className="min-w-[220px]">
              <select className="input" value={target} onChange={(e) => setTarget(e.target.value)}>
                {workloads.length === 0 && <option value="">No workloads</option>}
                {workloads.map((w) => (
                  <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                    {w.metadata.namespace}/{w.metadata.name}
                  </option>
                ))}
              </select>
            </Field>
            <button type="button" className="btn btn-primary" disabled={busy || !target} onClick={() => void analyzeExisting()}>
              {busy ? 'Analyzing…' : 'Analyze'}
            </button>
          </div>
        ) : (
          <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <Field label="Name">
              <input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            </Field>
            <Field label="Runtime">
              <select className="input" value={form.runtime} onChange={(e) => setForm({ ...form, runtime: e.target.value })}>
                <option value="process">process</option>
                <option value="docker">docker</option>
              </select>
            </Field>
            <Field label="Replicas">
              <input className="input" value={form.replicas} onChange={(e) => setForm({ ...form, replicas: e.target.value })} />
            </Field>
            <Field label="CPU">
              <input className="input" value={form.cpu} onChange={(e) => setForm({ ...form, cpu: e.target.value })} />
            </Field>
            <Field label="Memory">
              <input className="input" value={form.memory} onChange={(e) => setForm({ ...form, memory: e.target.value })} />
            </Field>
            <div className="flex items-end">
              <button type="button" className="btn btn-primary w-full" disabled={busy} onClick={() => void analyzeProposed()}>
                {busy ? 'Analyzing…' : 'Analyze'}
              </button>
            </div>
          </div>
        )}
      </Card>
      {report && (
        <Card title="Risk report" subtitle={`${report.namespace}/${report.workload} · analyzed from current cluster state`}>
          <RiskReportView report={report} />
        </Card>
      )}
    </div>
  );
}

function TwinTab({ workloads, onError }: { workloads: Workload[]; onError: (e: unknown) => void }) {
  const [changes, setChanges] = useState<TwinChangeDraft[]>([{ ...EMPTY_TWIN }]);
  const [result, setResult] = useState<TwinResult | null>(null);
  const [busy, setBusy] = useState(false);
  const nodes = useApi<{ items: { metadata: { name: string } }[] }>(['nodes'], '/api/v1/nodes', 15000);
  const nodeNames = useMemo(() => (nodes.data?.items ?? []).map((n) => n.metadata.name), [nodes.data]);

  const setChange = (i: number, patch: Partial<TwinChangeDraft>) => setChanges((cur) => cur.map((c, idx) => (idx === i ? { ...c, ...patch } : c)));

  const buildChange = (c: TwinChangeDraft): Record<string, unknown> | string => {
    switch (c.op) {
      case 'add-node': {
        if (!c.name.trim()) return 'add-node needs a node name';
        const cpu = parseCPU(c.cpu);
        const mem = parseMemory(c.memory);
        if (!Number.isFinite(cpu) || cpu <= 0 || !Number.isFinite(mem) || mem <= 0) return 'add-node needs positive CPU and memory';
        return { op: 'add-node', name: c.name.trim(), capacity: { cpuMilli: cpu, memoryBytes: mem }, runtimes: ['process'] };
      }
      case 'remove-node':
      case 'drain-node':
      case 'undrain-node':
        if (!c.name.trim()) return `${c.op} needs a node name`;
        return { op: c.op, node: c.name.trim() };
      case 'scale-workload': {
        if (!c.name.trim()) return 'scale-workload needs a workload';
        const replicas = Number(c.replicas);
        if (!Number.isInteger(replicas) || replicas < 0 || replicas > 1000) return 'scale-workload needs replicas between 0 and 1000';
        const [ns, name] = c.name.includes('/') ? c.name.split('/') : ['default', c.name];
        return { op: 'scale-workload', namespace: ns, name, replicas };
      }
      case 'add-workload': {
        const tpl = workloads.find((w) => `${w.metadata.namespace}/${w.metadata.name}` === c.template);
        if (!tpl) return 'add-workload needs a template workload';
        if (!c.name.trim()) return 'add-workload needs a name';
        const replicas = Number(c.replicas);
        if (!Number.isInteger(replicas) || replicas < 0) return 'add-workload needs non-negative replicas';
        return {
          op: 'add-workload',
          namespace: 'default',
          workload: {
            apiVersion: 'bowline.io/v1',
            kind: 'Workload',
            metadata: { name: c.name.trim(), namespace: 'default' },
            spec: { ...tpl.spec, replicas },
          },
        };
      }
      default:
        return `unknown op ${c.op}`;
    }
  };

  const run = async () => {
    const built: Record<string, unknown>[] = [];
    for (const c of changes) {
      const b = buildChange(c);
      if (typeof b === 'string') {
        onError(new Error(b));
        return;
      }
      built.push(b);
    }
    setBusy(true);
    try {
      setResult(await api<TwinResult>('/api/v1/intelligence/twin', { method: 'POST', body: { changes: built } }));
    } catch (err) {
      onError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Card
        title="Digital twin"
        subtitle="Simulates hypothetical changes against a copy of the current cluster: adds/removes nodes, drains nodes, scales or adds workloads, then re-runs the real scheduler. Nothing in the cluster is changed."
      >
        <div className="flex flex-col gap-3">
          {changes.map((c, i) => (
            <div key={i} className="rounded-lg border border-ink-700/60 bg-ink-950/40 p-3">
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
                <Field label="Operation">
                  <select className="input" value={c.op} onChange={(e) => setChange(i, { op: e.target.value, name: '' })}>
                    <option value="add-node">add-node</option>
                    <option value="remove-node">remove-node</option>
                    <option value="drain-node">drain-node</option>
                    <option value="undrain-node">undrain-node</option>
                    <option value="scale-workload">scale-workload</option>
                    <option value="add-workload">add-workload (from template)</option>
                  </select>
                </Field>
                {(c.op === 'add-node' || c.op === 'remove-node' || c.op === 'drain-node' || c.op === 'undrain-node') && (
                  <>
                    <Field label="Node name" hint={c.op === 'add-node' ? 'New node to simulate' : 'Existing node'}>
                      {c.op === 'add-node' ? (
                        <input className="input" value={c.name} onChange={(e) => setChange(i, { name: e.target.value })} placeholder="sim-node-2" />
                      ) : (
                        <select className="input" value={c.name} onChange={(e) => setChange(i, { name: e.target.value })}>
                          <option value="">Select node…</option>
                          {nodeNames.map((n) => (
                            <option key={n} value={n}>
                              {n}
                            </option>
                          ))}
                        </select>
                      )}
                    </Field>
                    {c.op === 'add-node' && (
                      <>
                        <Field label="CPU capacity">
                          <input className="input" value={c.cpu} onChange={(e) => setChange(i, { cpu: e.target.value })} />
                        </Field>
                        <Field label="Memory capacity">
                          <input className="input" value={c.memory} onChange={(e) => setChange(i, { memory: e.target.value })} />
                        </Field>
                      </>
                    )}
                  </>
                )}
                {c.op === 'scale-workload' && (
                  <>
                    <Field label="Workload" className="lg:col-span-2">
                      <select className="input" value={c.name} onChange={(e) => setChange(i, { name: e.target.value })}>
                        <option value="">Select workload…</option>
                        {workloads.map((w) => (
                          <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                            {w.metadata.namespace}/{w.metadata.name}
                          </option>
                        ))}
                      </select>
                    </Field>
                    <Field label="Target replicas">
                      <input className="input" value={c.replicas} onChange={(e) => setChange(i, { replicas: e.target.value })} />
                    </Field>
                  </>
                )}
                {c.op === 'add-workload' && (
                  <>
                    <Field label="Template workload" className="lg:col-span-2">
                      <select className="input" value={c.template} onChange={(e) => setChange(i, { template: e.target.value })}>
                        <option value="">Select template…</option>
                        {workloads.map((w) => (
                          <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                            {w.metadata.namespace}/{w.metadata.name}
                          </option>
                        ))}
                      </select>
                    </Field>
                    <Field label="New workload name">
                      <input className="input" value={c.name} onChange={(e) => setChange(i, { name: e.target.value })} placeholder="twin-copy" />
                    </Field>
                    <Field label="Replicas">
                      <input className="input" value={c.replicas} onChange={(e) => setChange(i, { replicas: e.target.value })} />
                    </Field>
                  </>
                )}
              </div>
              <div className="mt-2 flex justify-end">
                <button type="button" className="btn btn-sm btn-danger" disabled={changes.length === 1} onClick={() => setChanges((cur) => cur.filter((_, idx) => idx !== i))}>
                  Remove change
                </button>
              </div>
            </div>
          ))}
          <div className="flex flex-wrap gap-2">
            <button type="button" className="btn btn-sm" onClick={() => setChanges((cur) => [...cur, { ...EMPTY_TWIN }])}>
              + Add change
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void run()}>
              {busy ? 'Simulating…' : 'Run simulation'}
            </button>
          </div>
        </div>
      </Card>

      {result && (
        <Card
          title="Simulation result"
          subtitle={`Simulated at ${fmtDateTime(result.simulatedAt)} · applied: ${result.applied ? 'yes' : 'no (simulation only)'}`}
          actions={
            <span className="flex flex-wrap gap-1.5">
              <Badge tone="green">{result.summary.placed} placed</Badge>
              <Badge tone={result.summary.unscheduled > 0 ? 'red' : 'slate'}>{result.summary.unscheduled} unscheduled</Badge>
              <Badge tone="amber">{result.summary.evictedAllocations} evicted</Badge>
              <Badge tone="cyan">+{result.summary.createdAllocations} / -{result.summary.removedAllocations} allocations</Badge>
            </span>
          }
        >
          <div className="flex flex-col gap-4">
            <div>
              <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Applied changes (simulated)</h3>
              <ul className="list-disc space-y-1 pl-5 text-sm text-slate-300">
                {result.changes.map((c, i) => (
                  <li key={i}>{c}</li>
                ))}
              </ul>
            </div>
            <div className="overflow-x-auto">
              <table className="table-base">
                <thead>
                  <tr>
                    <th>Capacity</th>
                    <th className="text-right">Ready nodes</th>
                    <th className="text-right">CPU capacity</th>
                    <th className="text-right">CPU allocated</th>
                    <th className="text-right">Memory allocated</th>
                    <th className="text-right">Scheduled</th>
                    <th className="text-right">Unplaced</th>
                  </tr>
                </thead>
                <tbody>
                  {(['before', 'after'] as const).map((phase) => {
                    const c = result[phase];
                    return (
                      <tr key={phase}>
                        <td className="font-medium capitalize text-slate-200">{phase}</td>
                        <td className="text-right tabular-nums">{c.readyNodes}</td>
                        <td className="text-right tabular-nums">{fmtCPU(c.cpuCapacityMilli)}</td>
                        <td className="text-right tabular-nums">{fmtCPU(c.cpuAllocatedMilli)} ({fmtPct(c.cpuAllocatedPercent)})</td>
                        <td className="text-right tabular-nums">{fmtBytes(c.memoryAllocatedBytes)} ({fmtPct(c.memoryAllocatedPercent)})</td>
                        <td className="text-right tabular-nums">{c.scheduledAllocations}</td>
                        <td className="text-right tabular-nums">{c.unplacedAllocations}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {result.placement.length > 0 && (
              <div>
                <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Projected placement</h3>
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Allocation</th>
                        <th>Workload</th>
                        <th>Node</th>
                        <th>Status</th>
                        <th>Reason</th>
                      </tr>
                    </thead>
                    <tbody>
                      {result.placement.map((p, i) => (
                        <tr key={`${p.allocation}-${i}`}>
                          <td className="mono text-cyan-300/90">{p.allocation}</td>
                          <td className="text-xs text-slate-400">{p.namespace}/{p.workload}</td>
                          <td className="text-slate-300">{p.node || '—'}</td>
                          <td className="flex flex-wrap gap-1">
                            {p.scheduled ? <Badge tone="green">scheduled</Badge> : <Badge tone="red">unplaced</Badge>}
                            {p.created && <Badge tone="cyan">new</Badge>}
                          </td>
                          <td className="max-w-[360px] text-xs text-slate-400">{p.reason}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}
            <div>
              <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Node projection</h3>
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Node</th>
                      <th>Phase</th>
                      <th className="text-right">CPU allocated</th>
                      <th className="text-right">Memory allocated</th>
                      <th className="text-right">Allocations</th>
                      <th>Change</th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.nodes.map((n) => (
                      <tr key={n.node}>
                        <td className="font-medium text-slate-200">
                          {n.node} {n.simulated && <Badge tone="violet">simulated</Badge>}
                        </td>
                        <td><PhaseBadge value={n.phase} /></td>
                        <td className="text-right tabular-nums">{fmtCPU(n.cpuAllocatedMilli)} ({fmtPct(n.cpuAllocatedPercent)})</td>
                        <td className="text-right tabular-nums">{fmtBytes(n.memoryAllocatedBytes)} ({fmtPct(n.memoryAllocatedPercent)})</td>
                        <td className="text-right tabular-nums">{n.allocations}</td>
                        <td className="text-xs text-slate-400">{n.change || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
            {result.summary.warnings && result.summary.warnings.length > 0 && (
              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-200">
                <div className="mb-1 font-semibold">Warnings</div>
                <ul className="list-disc space-y-0.5 pl-4">
                  {result.summary.warnings.map((w, i) => (
                    <li key={i}>{w}</li>
                  ))}
                </ul>
              </div>
            )}
            <div className="grid gap-4 lg:grid-cols-2">
              <div>
                <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Assumptions</h3>
                <ul className="list-disc space-y-1 pl-5 text-xs text-slate-400">
                  {result.assumptions.map((a, i) => (
                    <li key={i}>{a}</li>
                  ))}
                </ul>
              </div>
              <div>
                <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Uncertainty</h3>
                <p className="text-xs text-slate-400">{result.uncertainty}</p>
              </div>
            </div>
            <details>
              <summary className="cursor-pointer text-xs text-slate-500">Raw result JSON</summary>
              <div className="mt-2">
                <JsonBlock value={result} maxHeight="300px" />
              </div>
            </details>
          </div>
        </Card>
      )}
    </div>
  );
}

function IncidentsTab({ workloads }: { workloads: Workload[] }) {
  const [target, setTarget] = useState('');
  useEffect(() => {
    if (!target && workloads.length > 0) setTarget(`${workloads[0].metadata.namespace}/${workloads[0].metadata.name}`);
  }, [workloads, target]);
  const [ns, name] = target ? (target.includes('/') ? target.split('/') : ['default', target]) : ['', ''];
  const incident = useApi<IncidentSummary>(
    ['intelligence', 'incident', ns, name],
    target ? `/api/v1/intelligence/incidents?namespace=${encodeURIComponent(ns)}&name=${encodeURIComponent(name)}` : null,
    10000,
  );

  return (
    <div className="flex flex-col gap-4">
      <Card title="Incident correlation" subtitle="Builds a factual summary and timeline for a workload and lists possible causes with confidence. Hypotheses are ranked possibilities, not confirmed root causes.">
        <Field label="Workload" className="max-w-sm">
          <select className="input" value={target} onChange={(e) => setTarget(e.target.value)}>
            {workloads.length === 0 && <option value="">No workloads</option>}
            {workloads.map((w) => (
              <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                {w.metadata.namespace}/{w.metadata.name}
              </option>
            ))}
          </select>
        </Field>
      </Card>
      {incident.error ? (
        <ErrorBox error={incident.error} onRetry={() => void incident.refetch()} />
      ) : !target ? (
        <Empty title="No workloads to analyze" />
      ) : !incident.data ? (
        <Spinner />
      ) : (
        <Card
          title={
            <span className="flex flex-wrap items-center gap-2">
              {incident.data.namespace}/{incident.data.workload} <PhaseBadge value={incident.data.phase} />
              <span className="text-xs font-normal text-slate-500">generated {fmtDateTime(incident.data.generatedAt)}</span>
            </span>
          }
        >
          <div className="grid gap-5 lg:grid-cols-2">
            <div className="flex flex-col gap-4">
              <div>
                <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Facts</h3>
                {incident.data.facts.length === 0 ? <p className="text-sm text-slate-500">No facts recorded.</p> : <ul className="list-disc space-y-1 pl-5 text-sm text-slate-300">{incident.data.facts.map((f, i) => <li key={i}>{f}</li>)}</ul>}
              </div>
              <div>
                <h3 className="mb-1 text-xs font-semibold uppercase tracking-wider text-slate-400">Timeline</h3>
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
              <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">Hypotheses</h3>
              <HypothesisList hypotheses={incident.data.hypotheses} />
            </div>
          </div>
        </Card>
      )}
    </div>
  );
}
