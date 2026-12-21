import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import type { EventItem } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, Field, PageHeader, PhaseBadge, Spinner } from '../components/ui';
import { fmtDateTime, timeAgo } from '../format';

export default function Events() {
  const [severity, setSeverity] = useState('');
  const [kind, setKind] = useState('');
  const [name, setName] = useState('');
  const [limit, setLimit] = useState('100');

  const q = useMemo(() => {
    const p = new URLSearchParams();
    if (severity) p.set('severity', severity);
    if (kind) p.set('kind', kind);
    if (name.trim()) p.set('name', name.trim());
    p.set('limit', limit);
    return `?${p.toString()}`;
  }, [severity, kind, name, limit]);

  const events = useApi<{ items: EventItem[] }>(['events', q], `/api/v1/events${q}`, 5000);
  const kinds = ['Workload', 'Allocation', 'Node', 'Cluster', 'Recommendation', 'AutomationPolicy', 'AutomationAction', 'Approval', 'Secret', 'User'];

  return (
    <div>
      <PageHeader
        title="Events"
        subtitle="Chronological control-plane events: scheduling decisions, allocation lifecycle, workload phase changes, node health, automation actions, approvals and intelligence recommendations. Newest first."
      />
      <Card className="mb-4" bodyClass="card-body">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
          <Field label="Severity">
            <select className="input" value={severity} onChange={(e) => setSeverity(e.target.value)}>
              <option value="">All severities</option>
              <option value="info">info</option>
              <option value="warning">warning</option>
              <option value="critical">critical</option>
            </select>
          </Field>
          <Field label="Resource kind">
            <select className="input" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">All kinds</option>
              {kinds.map((k) => (
                <option key={k} value={k}>
                  {k}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Resource name">
            <input className="input" placeholder="ticker" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Limit">
            <select className="input" value={limit} onChange={(e) => setLimit(e.target.value)}>
              {['50', '100', '200', '500'].map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
          </Field>
          <div className="flex items-end">
            <button type="button" className="btn" onClick={() => void events.refetch()}>
              Refresh
            </button>
          </div>
        </div>
      </Card>

      {events.error && <ErrorBox error={events.error} onRetry={() => void events.refetch()} />}
      {!events.data ? (
        <Spinner />
      ) : events.data.items.length === 0 ? (
        <Empty title="No events match" hint="Events are emitted by controllers, the scheduler, the API and the automation engine as the cluster changes." />
      ) : (
        <Card bodyClass="">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Time</th>
                  <th>Type</th>
                  <th>Reason</th>
                  <th>Resource</th>
                  <th>Severity</th>
                  <th>Actor / source</th>
                  <th>Message</th>
                </tr>
              </thead>
              <tbody>
                {[...events.data.items].reverse().map((e) => {
                  const wl = e.kind === 'Workload' || e.kind === 'Allocation';
                  return (
                    <tr key={e.id}>
                      <td className="whitespace-nowrap text-xs text-slate-400" title={fmtDateTime(e.timestamp)}>
                        <div>{fmtDateTime(e.timestamp)}</div>
                        <div className="text-[10px] text-slate-600">{timeAgo(e.timestamp)}</div>
                      </td>
                      <td className="text-xs">{e.type}</td>
                      <td className="whitespace-nowrap text-xs font-medium text-slate-200">{e.reason}</td>
                      <td className="text-xs">
                        {wl && e.name ? (
                          <Link to={`/workloads/${e.namespace || 'default'}/${e.kind === 'Allocation' ? e.name.replace(/-\d+$/, '') : e.name}`} className="mono text-cyan-300 hover:underline">
                            {e.kind}/{e.namespace ? `${e.namespace}/` : ''}
                            {e.name}
                          </Link>
                        ) : (
                          <span className="mono text-slate-300">
                            {e.kind}/{e.namespace ? `${e.namespace}/` : ''}
                            {e.name}
                          </span>
                        )}
                      </td>
                      <td>
                        <PhaseBadge value={e.severity} />
                      </td>
                      <td className="text-xs text-slate-400">
                        {e.actor || e.source}
                        {e.actor && <Badge tone="slate">{e.source}</Badge>}
                      </td>
                      <td className="max-w-[520px] text-xs text-slate-300">{e.message}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </Card>
      )}
    </div>
  );
}
