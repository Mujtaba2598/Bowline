import { useState } from 'react';
import { downloadFile } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, JsonBlock, KV, PageHeader, PhaseBadge, Spinner, Stat, Tabs, useToast } from '../components/ui';
import { fmtBytes, fmtDateTime, timeAgo } from '../format';

interface HealthResponse {
  status: string;
  checks: { name: string; status: string; message: string }[];
  time: string;
}

interface DiagnosticsResponse {
  generatedAt: string;
  overall: string;
  summary: { ok: number; info: number; warn: number; fail: number };
  checks: { id: string; category: string; status: string; title: string; detail: string; remedy?: string }[];
}

interface ControllersResponse {
  controllers: {
    name: string;
    processed: number;
    errors: number;
    consecutiveErrors: number;
    requeues: number;
    queueDepth: number;
    lastRunAt: string;
    lastError?: string;
    healthy: boolean;
    stalled: boolean;
  }[];
  automation: Record<string, unknown>;
  intelligence: { enabled: boolean; intervalSeconds: number };
}

interface InfoResponse {
  version: string;
  serverTime: string;
  startedAt: string;
  uptimeSeconds: number;
  server: { listenAddr: string; tlsEnabled: boolean; mtlsEnabled: boolean; dashboardConfigured: boolean; dataDir: string };
  storage: { objects?: number; objectsByKind?: Record<string, number>; logLines?: number; events?: number; auditRecords?: number; metricSamples?: number; fileSizeBytes?: number; revision?: number };
  components: { api: { enabled: boolean }; controllers: { enabled: boolean; items: ControllersResponse['controllers'] }; intelligence: Record<string, unknown>; automation: Record<string, unknown> };
  go: { version: string; numCPU: number; goroutines: number; allocBytes: number; sysBytes: number; numGC: number };
  federation: { status: string; note: string };
}

function uptime(seconds: number): string {
  const s = Math.floor(seconds);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h ${m}m`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m ${s % 60}s`;
}

export default function System() {
  const toast = useToast();
  const [tab, setTab] = useState('health');
  const health = useApi<HealthResponse>(['system', 'health'], '/api/v1/system/health', 8000);
  const diagnostics = useApi<DiagnosticsResponse>(['system', 'diagnostics'], tab === 'diagnostics' ? '/api/v1/system/diagnostics' : null, 10000);
  const controllers = useApi<ControllersResponse>(['system', 'controllers'], tab === 'controllers' ? '/api/v1/system/controllers' : null, 5000);
  const info = useApi<InfoResponse>(['system', 'info'], tab === 'server' ? '/api/v1/system/info' : null, 10000);
  const config = useApi<Record<string, unknown>>(['system', 'config'], tab === 'server' ? '/api/v1/config' : null);
  const [backupBusy, setBackupBusy] = useState(false);
  const [backupName, setBackupName] = useState('');

  const downloadBackup = async () => {
    setBackupBusy(true);
    try {
      const name = await downloadFile('/api/v1/system/backup', 'bowline-backup.db');
      setBackupName(name);
      toast.ok(`Backup downloaded: ${name}`);
    } catch (err) {
      toast.err(err);
    } finally {
      setBackupBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title="System"
        subtitle="Health of the control plane, self-diagnostics with remedies, controller status, server information and a consistent database backup. The diagnostics are honest about what is not covered."
      />
      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'health', label: 'Health' },
          { id: 'diagnostics', label: 'Diagnostics' },
          { id: 'controllers', label: 'Controllers' },
          { id: 'server', label: 'Server & backup' },
        ]}
      />

      {tab === 'health' && (
        <div className="flex flex-col gap-4">
          {health.error ? (
            <ErrorBox error={health.error} onRetry={() => void health.refetch()} />
          ) : !health.data ? (
            <Spinner />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <Stat label="Overall" value={health.data.status} tone={health.data.status === 'ok' ? 'green' : health.data.status === 'degraded' ? 'amber' : 'red'} />
                <Stat label="Checks" value={health.data.checks.length} />
                <Stat label="Healthy" value={health.data.checks.filter((c) => c.status === 'ok').length} tone="green" />
                <Stat label="Needs attention" value={health.data.checks.filter((c) => c.status !== 'ok').length} tone={health.data.checks.some((c) => c.status !== 'ok') ? 'amber' : 'slate'} />
              </div>
              <Card title="Checks" subtitle={`Evaluated at ${fmtDateTime(health.data.time)}`} bodyClass="">
                <ul className="divide-y divide-ink-800/80">
                  {health.data.checks.map((c) => (
                    <li key={c.name} className="flex flex-wrap items-start gap-3 px-4 py-3">
                      <span className="w-36 shrink-0 text-sm font-medium text-slate-200">{c.name}</span>
                      <PhaseBadge value={c.status} />
                      <span className="min-w-0 flex-1 text-sm text-slate-400">{c.message}</span>
                    </li>
                  ))}
                </ul>
              </Card>
              <p className="text-[11px] text-slate-500">
                /healthz (liveness) and /readyz (readiness) are public and used by load balancers and orchestrators.
              </p>
            </>
          )}
        </div>
      )}

      {tab === 'diagnostics' && (
        <div className="flex flex-col gap-4">
          {diagnostics.error ? (
            <ErrorBox error={diagnostics.error} onRetry={() => void diagnostics.refetch()} />
          ) : !diagnostics.data ? (
            <Spinner />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
                <Stat label="Overall" value={diagnostics.data.overall} tone={diagnostics.data.summary.fail > 0 ? 'red' : diagnostics.data.summary.warn > 0 ? 'amber' : 'green'} />
                <Stat label="Passed" value={diagnostics.data.summary.ok} tone="green" />
                <Stat label="Info" value={diagnostics.data.summary.info} />
                <Stat label="Warnings" value={diagnostics.data.summary.warn} tone={diagnostics.data.summary.warn > 0 ? 'amber' : 'slate'} />
                <Stat label="Failures" value={diagnostics.data.summary.fail} tone={diagnostics.data.summary.fail > 0 ? 'red' : 'slate'} />
              </div>
              {diagnostics.data.checks.filter((c) => c.status !== 'ok').length > 0 && (
                <div className="flex flex-col gap-3">
                  {diagnostics.data.checks
                    .filter((c) => c.status !== 'ok')
                    .map((c) => (
                      <Card key={c.id} title={<span className="flex flex-wrap items-center gap-2"><PhaseBadge value={c.status} /><span>{c.title}</span><Badge tone="slate">{c.category}</Badge></span>}>
                        <p className="text-sm text-slate-300">{c.detail}</p>
                        {c.remedy && (
                          <p className="mt-2 rounded-lg border border-cyan-500/25 bg-cyan-500/5 px-3 py-2 text-xs text-cyan-100/90">
                            <span className="font-semibold">Remedy: </span>
                            {c.remedy}
                          </p>
                        )}
                      </Card>
                    ))}
                </div>
              )}
              <Card title="Passed checks" subtitle="Checks that reported ok" bodyClass="">
                {diagnostics.data.checks.filter((c) => c.status === 'ok').length === 0 ? (
                  <div className="p-4"><Empty title="No passing checks" /></div>
                ) : (
                  <ul className="divide-y divide-ink-800/80">
                    {diagnostics.data.checks
                      .filter((c) => c.status === 'ok')
                      .map((c) => (
                        <li key={c.id} className="flex flex-wrap items-start gap-3 px-4 py-2.5">
                          <Badge tone="green">ok</Badge>
                          <span className="w-56 shrink-0 text-sm font-medium text-slate-200">{c.title}</span>
                          <span className="min-w-0 flex-1 text-xs text-slate-400">{c.detail}</span>
                        </li>
                      ))}
                  </ul>
                )}
              </Card>
              <p className="text-[11px] text-slate-500">Generated at {fmtDateTime(diagnostics.data.generatedAt)}.</p>
            </>
          )}
        </div>
      )}

      {tab === 'controllers' && (
        <div className="flex flex-col gap-4">
          {controllers.error ? (
            <ErrorBox error={controllers.error} onRetry={() => void controllers.refetch()} />
          ) : !controllers.data ? (
            <Spinner />
          ) : (
            <>
              <Card title="Controllers" subtitle="Each controller has a work queue; status shows processed items, errors, requeues, queue depth and whether it is making progress." bodyClass="">
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Controller</th>
                        <th>Health</th>
                        <th className="text-right">Processed</th>
                        <th className="text-right">Errors</th>
                        <th className="text-right">Consecutive errors</th>
                        <th className="text-right">Requeues</th>
                        <th className="text-right">Queue depth</th>
                        <th>Last run</th>
                        <th>Last error</th>
                      </tr>
                    </thead>
                    <tbody>
                      {controllers.data.controllers.map((c) => (
                        <tr key={c.name}>
                          <td className="font-medium text-slate-200">{c.name}</td>
                          <td>
                            <div className="flex flex-wrap gap-1">
                              {c.stalled ? <Badge tone="red">stalled</Badge> : c.healthy ? <Badge tone="green">healthy</Badge> : <Badge tone="amber">errors</Badge>}
                            </div>
                          </td>
                          <td className="text-right tabular-nums">{c.processed}</td>
                          <td className="text-right tabular-nums">{c.errors}</td>
                          <td className="text-right tabular-nums">{c.consecutiveErrors}</td>
                          <td className="text-right tabular-nums">{c.requeues}</td>
                          <td className="text-right tabular-nums">{c.queueDepth}</td>
                          <td className="whitespace-nowrap text-xs text-slate-400">{timeAgo(c.lastRunAt)}</td>
                          <td className="max-w-[320px] truncate text-xs text-rose-300" title={c.lastError}>
                            {c.lastError || '—'}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </Card>
              <div className="grid gap-4 lg:grid-cols-2">
                <Card title="Intelligence engine">
                  <dl className="divide-y divide-ink-800/70">
                    <KV label="Enabled">{String(controllers.data.intelligence.enabled)}</KV>
                    <KV label="Interval">{String(controllers.data.intelligence.intervalSeconds)} seconds</KV>
                  </dl>
                </Card>
                <Card title="Automation engine health">
                  <JsonBlock value={controllers.data.automation} maxHeight="220px" />
                </Card>
              </div>
            </>
          )}
        </div>
      )}

      {tab === 'server' && (
        <div className="flex flex-col gap-4">
          <Card
            title="Backup"
            subtitle="Downloads a consistent SQLite snapshot using VACUUM INTO. The download is audited."
            actions={
              <button type="button" className="btn btn-primary btn-sm" disabled={backupBusy} onClick={() => void downloadBackup()}>
                {backupBusy ? 'Preparing…' : 'Download backup'}
              </button>
            }
          >
            <p className="text-sm text-slate-300">
              Restoring is a manual step: stop the server, delete <code className="mono">bowline.db-wal</code> and <code className="mono">bowline.db-shm</code>, replace{' '}
              <code className="mono">bowline.db</code> with the backup file and start the server again. The backup contains encrypted secrets and the key is stored separately (data dir file or
              env var), so keep both.
            </p>
            {backupName && <p className="mt-2 text-xs text-emerald-300">Last downloaded file: {backupName}</p>}
          </Card>

          {info.error ? (
            <ErrorBox error={info.error} onRetry={() => void info.refetch()} />
          ) : !info.data ? (
            <Spinner />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <Stat label="Version" value={info.data.version} />
                <Stat label="Uptime" value={uptime(info.data.uptimeSeconds)} hint={`started ${fmtDateTime(info.data.startedAt)}`} />
                <Stat label="Database" value={fmtBytes(info.data.storage?.fileSizeBytes)} hint={`revision ${info.data.storage?.revision ?? '—'} · ${info.data.storage?.objects ?? 0} objects`} />
                <Stat label="Go runtime" value={info.data.go.version} hint={`${info.data.go.numCPU} CPU · ${info.data.go.goroutines} goroutines`} />
              </div>
              <div className="grid gap-4 lg:grid-cols-2">
                <Card title="Server" subtitle="From GET /api/v1/system/info">
                  <dl className="divide-y divide-ink-800/70">
                    <KV label="Listen address">{info.data.server.listenAddr}</KV>
                    <KV label="TLS">{info.data.server.tlsEnabled ? 'enabled' : 'disabled (plain HTTP)'}</KV>
                    <KV label="Agent mutual TLS">{info.data.server.mtlsEnabled ? 'required: agents must present a verified client certificate' : 'not configured (agents use node credentials)'}</KV>
                    <KV label="Dashboard">{info.data.server.dashboardConfigured ? 'served from --web-dir' : 'not configured'}</KV>
                    <KV label="Data directory"><span className="mono">{info.data.server.dataDir}</span></KV>
                    <KV label="Storage contents">
                      {info.data.storage?.logLines ?? 0} log lines · {info.data.storage?.events ?? 0} events · {info.data.storage?.auditRecords ?? 0} audit records · {info.data.storage?.metricSamples ?? 0} metric samples
                    </KV>
                    <KV label="Objects by kind">
                      <span className="flex flex-wrap gap-1">
                        {Object.entries(info.data.storage?.objectsByKind ?? {}).map(([k, v]) => (
                          <Badge key={k} tone="slate">
                            {k}: {v}
                          </Badge>
                        ))}
                      </span>
                    </KV>
                    <KV label="Memory (Go)">
                      {fmtBytes(info.data.go.allocBytes)} allocated · {fmtBytes(info.data.go.sysBytes)} from OS · {info.data.go.numGC} GC cycles
                    </KV>
                  </dl>
                </Card>
                <div className="flex flex-col gap-4">
                  <Card title="Federation" subtitle="Honest status">
                    <div className="flex items-center gap-2">
                      <Badge tone="amber">{info.data.federation.status}</Badge>
                    </div>
                    <p className="mt-2 text-xs text-slate-400">{info.data.federation.note}</p>
                  </Card>
                  <Card title="Sanitized configuration" subtitle="Secrets (JWT key, encryption key, join token, admin password) are never returned.">
                    {config.error ? <ErrorBox error={config.error} /> : !config.data ? <Spinner /> : <JsonBlock value={config.data} maxHeight="320px" />}
                  </Card>
                </div>
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}
