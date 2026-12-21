import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Recommendation } from '../api';
import { useApi } from '../hooks';
import { EvidenceList } from '../components/Decision';
import { Badge, Card, Empty, ErrorBox, Field, Modal, PageHeader, PhaseBadge, Spinner, useToast } from '../components/ui';
import { fmtDateTime, fmtPct, timeAgo } from '../format';

export default function Recommendations() {
  const toast = useToast();
  const qc = useQueryClient();
  const [kind, setKind] = useState('');
  const [severity, setSeverity] = useState('');
  const [state, setState] = useState('open');
  const q = useMemo(() => {
    const p = new URLSearchParams();
    if (kind) p.set('kind', kind);
    if (severity) p.set('severity', severity);
    if (state) p.set('state', state);
    const s = p.toString();
    return s ? `?${s}` : '';
  }, [kind, severity, state]);
  const recs = useApi<{ items: Recommendation[] }>(['recommendations', q], `/api/v1/recommendations${q}`, 10000);
  const [dismissing, setDismissing] = useState<Recommendation | null>(null);
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);

  const dismiss = async () => {
    if (!dismissing) return;
    setBusy(true);
    try {
      await api(`/api/v1/recommendations/${dismissing.metadata.namespace}/${dismissing.metadata.name}/dismiss`, {
        method: 'POST',
        body: { reason: reason.trim() || 'dismissed by operator' },
      });
      toast.ok('Recommendation dismissed. It stays hidden while the evidence signature is unchanged.');
      setDismissing(null);
      setReason('');
      void qc.invalidateQueries({ queryKey: ['recommendations'] });
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title="Recommendations"
        subtitle="Explainable insights produced by the local intelligence engine every 10 seconds. Each recommendation states what was observed, the proposed decision, the rationale, supporting evidence, confidence and uncertainty. Nothing here changes the cluster by itself."
      />

      <Card className="mb-4" bodyClass="card-body">
        <div className="grid gap-3 sm:grid-cols-3">
          <Field label="State">
            <select className="input" value={state} onChange={(e) => setState(e.target.value)}>
              <option value="open">Open</option>
              <option value="dismissed">Dismissed</option>
              <option value="">All</option>
            </select>
          </Field>
          <Field label="Severity">
            <select className="input" value={severity} onChange={(e) => setSeverity(e.target.value)}>
              <option value="">All severities</option>
              <option value="critical">critical</option>
              <option value="warning">warning</option>
              <option value="info">info</option>
            </select>
          </Field>
          <Field label="Kind">
            <select className="input" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">All kinds</option>
              {['forecast', 'anomaly', 'optimization', 'risk', 'health', 'incident', 'scheduling', 'security'].map((k) => (
                <option key={k} value={k}>
                  {k}
                </option>
              ))}
            </select>
          </Field>
        </div>
      </Card>

      {recs.error && <ErrorBox error={recs.error} onRetry={() => void recs.refetch()} />}
      {!recs.data ? (
        <Spinner />
      ) : recs.data.items.length === 0 ? (
        <Empty
          title="No recommendations match"
          hint="Recommendations are generated when the engine observes forecast exhaustion, anomalies, fragmentation, colocation risk, crash loops or security-relevant conditions such as disabled policies."
        />
      ) : (
        <div className="flex flex-col gap-4">
          {recs.data.items.map((r) => {
            const dismissed = r.status.state === 'dismissed';
            const res = r.spec.resourceKind ? `${r.spec.resourceKind}/${r.spec.resourceName}` : '';
            return (
              <Card
                key={r.metadata.name}
                title={
                  <span className="flex flex-wrap items-center gap-2">
                    <PhaseBadge value={r.spec.severity} />
                    <Badge tone="cyan">{r.spec.kind}</Badge>
                    <span className="text-slate-100">{r.spec.title}</span>
                    {dismissed && <Badge tone="slate">dismissed</Badge>}
                  </span>
                }
                subtitle={
                  <span>
                    {r.spec.summary}
                    {res && (
                      <>
                        {' · '}
                        {r.spec.resourceKind === 'Workload' ? (
                          <Link to={`/workloads/${r.spec.resourceNamespace ?? 'default'}/${r.spec.resourceName}`} className="text-cyan-300 hover:underline">
                            {res}
                          </Link>
                        ) : (
                          <span className="mono text-slate-400">{res}</span>
                        )}
                      </>
                    )}
                  </span>
                }
                actions={
                  <div className="flex items-center gap-2">
                    <span className="text-[11px] text-slate-500" title={fmtDateTime(r.metadata.createdAt)}>
                      {timeAgo(r.metadata.createdAt)}
                    </span>
                    {r.status.lastRefreshedAt && <span className="text-[11px] text-slate-500">refreshed {timeAgo(r.status.lastRefreshedAt)}</span>}
                    {!dismissed && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => {
                          setDismissing(r);
                          setReason('');
                        }}
                      >
                        Dismiss
                      </button>
                    )}
                  </div>
                }
              >
                <div className="grid gap-4 lg:grid-cols-3">
                  <div className="flex flex-col gap-3 lg:col-span-2">
                    <div>
                      <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Observed</div>
                      <p className="text-sm text-slate-200">{r.spec.observed}</p>
                    </div>
                    <div>
                      <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Decision</div>
                      <p className="text-sm text-slate-200">{r.spec.decision}</p>
                    </div>
                    <div>
                      <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Rationale</div>
                      <p className="text-sm text-slate-300">{r.spec.rationale}</p>
                    </div>
                    {r.spec.expectedOutcome && (
                      <div>
                        <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Expected outcome</div>
                        <p className="text-xs text-slate-400">{r.spec.expectedOutcome}</p>
                      </div>
                    )}
                  </div>
                  <div className="flex flex-col gap-3">
                    <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
                      <span>Confidence</span>
                      <Badge tone={(r.spec.confidence ?? 0) >= 0.8 ? 'green' : (r.spec.confidence ?? 0) >= 0.5 ? 'amber' : 'slate'}>{fmtPct((r.spec.confidence ?? 0) * 100, 0)}</Badge>
                      {r.spec.validUntil && <span className="text-slate-500">valid until {fmtDateTime(r.spec.validUntil)}</span>}
                    </div>
                    {r.spec.uncertainty && (
                      <div>
                        <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Uncertainty</div>
                        <p className="text-xs text-slate-400">{r.spec.uncertainty}</p>
                      </div>
                    )}
                    {dismissed && (
                      <div className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-2.5 text-xs text-slate-400">
                        Dismissed by {r.status.dismissedBy || 'operator'} {timeAgo(r.status.dismissedAt)}: {r.status.dismissReason || 'no reason given'}
                      </div>
                    )}
                    {r.spec.evidenceSignature && (
                      <div className="text-[10px] text-slate-600">
                        evidence signature <span className="mono">{r.spec.evidenceSignature}</span>
                      </div>
                    )}
                    <div>
                      <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Evidence</div>
                      <EvidenceList evidence={r.spec.evidence} />
                    </div>
                  </div>
                </div>
              </Card>
            );
          })}
        </div>
      )}

      <Modal open={dismissing !== null} title="Dismiss recommendation" onClose={() => setDismissing(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">
            The recommendation stays hidden while its evidence is unchanged. If the underlying condition changes materially, a new or refreshed recommendation appears again.
          </p>
          <Field label="Reason" hint="Recorded in the recommendation status and the audit log.">
            <input className="input" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Planned maintenance, known burst, accepted risk…" autoFocus />
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDismissing(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void dismiss()}>
              Dismiss
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
