import { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Approval, type AutomationAction, type AutomationPolicy } from '../api';
import { useApi } from '../hooks';
import { DecisionBlock } from '../components/Decision';
import { Badge, Card, Empty, ErrorBox, Field, JsonBlock, KV, Modal, PageHeader, PhaseBadge, Spinner, Stat, Tabs, useToast } from '../components/ui';
import { fmtDateTime, timeAgo, untilTime } from '../format';

const ALL_ACTIONS = ['reschedule-allocation', 'cordon-node', 'drain-node', 'restart-workload', 'scale-workload'];

interface AutomationHealth {
  lastEvaluatedAt?: string;
  lastError?: string;
  actionsLastHour: number;
  pendingApprovals: number;
  enabledPolicies: number;
  evaluationIntervalSeconds: number;
}

interface PolicyFormState {
  name: string;
  enabled: boolean;
  mode: 'enforce' | 'observe';
  allowedActions: string[];
  requireApprovalFor: string[];
  maxActionsPerHour: string;
  failureThreshold: string;
  approvalTtlMinutes: string;
  excludedNamespaces: string;
  description: string;
  resourceVersion: number;
}

function toForm(p: AutomationPolicy): PolicyFormState {
  return {
    name: p.metadata.name,
    enabled: p.spec.enabled,
    mode: (p.spec.mode as 'enforce' | 'observe') || 'enforce',
    allowedActions: p.spec.allowedActions ?? [],
    requireApprovalFor: p.spec.requireApprovalFor ?? [],
    maxActionsPerHour: String(p.spec.maxActionsPerHour ?? 0),
    failureThreshold: String(p.spec.failureThreshold ?? 3),
    approvalTtlMinutes: String(p.spec.approvalTtlMinutes ?? 60),
    excludedNamespaces: (p.spec.excludedNamespaces ?? []).join(', '),
    description: p.spec.description ?? '',
    resourceVersion: p.metadata.resourceVersion ?? 0,
  };
}

function policyBody(f: PolicyFormState) {
  return {
    apiVersion: 'bowline.io/v1',
    kind: 'AutomationPolicy',
    metadata: { name: f.name.trim(), namespace: 'default', resourceVersion: f.resourceVersion || undefined },
    spec: {
      enabled: f.enabled,
      mode: f.mode,
      allowedActions: f.allowedActions,
      requireApprovalFor: f.requireApprovalFor,
      maxActionsPerHour: Number(f.maxActionsPerHour) || 0,
      failureThreshold: Number(f.failureThreshold) || 3,
      approvalTtlMinutes: Number(f.approvalTtlMinutes) || 60,
      excludedNamespaces: f.excludedNamespaces.split(',').map((s) => s.trim()).filter(Boolean),
      description: f.description.trim(),
    },
  };
}

function CheckList({ options, selected, onChange }: { options: string[]; selected: string[]; onChange: (next: string[]) => void }) {
  return (
    <div className="flex flex-wrap gap-2">
      {options.map((a) => {
        const on = selected.includes(a);
        return (
          <button
            key={a}
            type="button"
            className={`badge cursor-pointer ${on ? 'badge-cyan' : 'badge-slate opacity-60'}`}
            onClick={() => onChange(on ? selected.filter((x) => x !== a) : [...selected, a])}
          >
            {on ? '✓' : '·'} {a}
          </button>
        );
      })}
    </div>
  );
}

export default function Automation() {
  const toast = useToast();
  const qc = useQueryClient();
  const [tab, setTab] = useState('approvals');
  const [approvalState, setApprovalState] = useState('pending');
  const [actionState, setActionState] = useState('');

  const health = useApi<AutomationHealth>(['automation', 'health'], '/api/v1/automation/health', 8000);
  const policies = useApi<{ items: AutomationPolicy[]; health: AutomationHealth }>(['policies'], '/api/v1/automation/policies', 10000);
  const approvals = useApi<{ items: Approval[] }>(['approvals', approvalState], `/api/v1/automation/approvals?state=${encodeURIComponent(approvalState)}`, 6000);
  const actions = useApi<{ items: AutomationAction[] }>(['actions', actionState], `/api/v1/automation/actions${actionState ? `?state=${encodeURIComponent(actionState)}` : ''}`, 8000);

  const [editing, setEditing] = useState<PolicyFormState | null>(null);
  const [isNew, setIsNew] = useState(false);
  const [saving, setSaving] = useState(false);
  const [deletingPolicy, setDeletingPolicy] = useState<AutomationPolicy | null>(null);

  const [deciding, setDeciding] = useState<{ approval: Approval; action: 'approve' | 'reject' } | null>(null);
  const [decisionReason, setDecisionReason] = useState('');
  const [decisionBusy, setDecisionBusy] = useState(false);
  const [detailAction, setDetailAction] = useState<AutomationAction | null>(null);
  const [detailApproval, setDetailApproval] = useState<Approval | null>(null);

  const refreshAll = () => {
    void qc.invalidateQueries({ queryKey: ['approvals'] });
    void qc.invalidateQueries({ queryKey: ['actions'] });
    void qc.invalidateQueries({ queryKey: ['policies'] });
    void qc.invalidateQueries({ queryKey: ['automation'] });
  };

  const pendingCount = approvals.data?.items.filter((a) => a.status.state === 'pending').length ?? 0;

  const openNewPolicy = () => {
    setIsNew(true);
    setEditing({
      name: '',
      enabled: true,
      mode: 'enforce',
      allowedActions: ['reschedule-allocation'],
      requireApprovalFor: ['cordon-node', 'drain-node', 'restart-workload', 'scale-workload'],
      maxActionsPerHour: '20',
      failureThreshold: '3',
      approvalTtlMinutes: '60',
      excludedNamespaces: '',
      description: '',
      resourceVersion: 0,
    });
  };

  const savePolicy = async () => {
    if (!editing) return;
    if (!/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(editing.name.trim())) {
      toast.err(new Error('Policy name must contain lowercase letters, digits and dashes only.'));
      return;
    }
    if (editing.requireApprovalFor.some((a) => !editing.allowedActions.includes(a))) {
      toast.err(new Error('Every action that requires approval must also be an allowed action.'));
      return;
    }
    setSaving(true);
    try {
      if (isNew) {
        await api('/api/v1/automation/policies', { method: 'POST', body: policyBody(editing) });
        toast.ok(`Policy ${editing.name.trim()} created`);
      } else {
        await api(`/api/v1/automation/policies/${encodeURIComponent(editing.name)}`, { method: 'PUT', body: policyBody(editing) });
        toast.ok(`Policy ${editing.name} updated`);
      }
      setEditing(null);
      refreshAll();
    } catch (err) {
      toast.err(err);
    } finally {
      setSaving(false);
    }
  };

  const removePolicy = async () => {
    if (!deletingPolicy) return;
    setSaving(true);
    try {
      await api(`/api/v1/automation/policies/${encodeURIComponent(deletingPolicy.metadata.name)}`, { method: 'DELETE' });
      toast.ok(`Policy ${deletingPolicy.metadata.name} deleted`);
      setDeletingPolicy(null);
      refreshAll();
    } catch (err) {
      toast.err(err);
    } finally {
      setSaving(false);
    }
  };

  const submitDecision = async () => {
    if (!deciding) return;
    setDecisionBusy(true);
    try {
      const res = await api<Approval>(`/api/v1/automation/approvals/${encodeURIComponent(deciding.approval.metadata.name)}/${deciding.action}`, {
        method: 'POST',
        body: { reason: decisionReason.trim() },
      });
      if (res.status?.state === 'failed') {
        toast.err(new Error(`The action failed: ${res.status.result || 'see the approval record'}`));
      } else {
        toast.ok(deciding.action === 'approve' ? `Approved and executed: ${res.status?.result || 'done'}` : 'Approval rejected');
      }
      setDeciding(null);
      setDecisionReason('');
      refreshAll();
    } catch (err) {
      toast.err(err);
    } finally {
      setDecisionBusy(false);
    }
  };

  const tail = (p: Approval | AutomationAction) =>
    p.spec.targetNamespace ? `${p.spec.targetNamespace}/${p.spec.targetName}` : p.spec.targetName;

  return (
    <div>
      <PageHeader
        title="Automation"
        subtitle="Policies define which recovery actions the engine may take on its own and which need operator approval. Every detection, decision and executed action is recorded with its observed state, rationale, evidence and result. High-impact actions never run silently."
        actions={
          <>
            <span className="text-xs text-slate-500">{health.data?.enabledPolicies ?? 0} enabled policies · {health.data?.actionsLastHour ?? 0} actions/hour</span>
            <button type="button" className="btn btn-primary btn-sm" onClick={openNewPolicy}>
              New policy
            </button>
          </>
        }
      />
      {health.data?.lastError && (
        <div className="mb-4 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">Last evaluation error: {health.data.lastError}</div>
      )}
      <Tabs
        active={tab}
        onChange={setTab}
        tabs={[
          { id: 'approvals', label: 'Approvals', badge: pendingCount || approvals.data?.items.length },
          { id: 'policies', label: 'Policies', badge: policies.data?.items.length },
          { id: 'actions', label: 'Action history', badge: actions.data?.items.length },
          { id: 'health', label: 'Engine health' },
        ]}
      />

      {tab === 'approvals' && (
        <div className="flex flex-col gap-4">
          <Card bodyClass="card-body py-3">
            <div className="flex flex-wrap items-end gap-3">
              <Field label="State" className="w-48">
                <select className="input" value={approvalState} onChange={(e) => setApprovalState(e.target.value)}>
                  <option value="pending">Pending</option>
                  <option value="">All states</option>
                  {['approved', 'rejected', 'expired', 'executed', 'failed'].map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </select>
              </Field>
              <button type="button" className="btn btn-sm" onClick={() => void approvals.refetch()}>
                Refresh
              </button>
              <span className="ml-auto text-xs text-slate-500">Approval requests expire automatically after the policy TTL.</span>
            </div>
          </Card>
          {approvals.error && <ErrorBox error={approvals.error} onRetry={() => void approvals.refetch()} />}
          {!approvals.data ? (
            <Spinner />
          ) : approvals.data.items.length === 0 ? (
            <Empty
              title={approvalState === 'pending' ? 'No pending approvals' : 'No approval requests match'}
              hint="The engine creates an approval request when it detects a condition that needs a high-impact action (cordon, drain, restart, scale) and the policy requires approval for that action."
            />
          ) : (
            approvals.data.items.map((ap) => {
              const pending = ap.status.state === 'pending';
              return (
                <Card
                  key={ap.metadata.name}
                  title={
                    <span className="flex flex-wrap items-center gap-2">
                      <PhaseBadge value={ap.status.state} />
                      <Badge tone="violet">{ap.spec.action}</Badge>
                      <span className="mono text-cyan-300/90">{tail(ap)}</span>
                      <span className="text-xs font-normal text-slate-500">{ap.spec.targetKind}</span>
                    </span>
                  }
                  subtitle={
                    <span>
                      requested by {ap.spec.requestedBy} {timeAgo(ap.metadata.createdAt)} · {ap.spec.trigger || 'trigger not recorded'} · expires {untilTime(ap.spec.expiresAt)}
                    </span>
                  }
                  actions={
                    pending ? (
                      <>
                        <button type="button" className="btn btn-sm btn-primary" onClick={() => { setDeciding({ approval: ap, action: 'approve' }); setDecisionReason(''); }}>
                          Approve & execute
                        </button>
                        <button type="button" className="btn btn-sm btn-danger" onClick={() => { setDeciding({ approval: ap, action: 'reject' }); setDecisionReason(''); }}>
                          Reject
                        </button>
                      </>
                    ) : (
                      <button type="button" className="btn btn-sm" onClick={() => setDetailApproval(ap)}>
                        Details
                      </button>
                    )
                  }
                >
                  <div className="grid gap-4 lg:grid-cols-3">
                    <div className="lg:col-span-2">
                      <DecisionBlock
                        observed={ap.spec.observed}
                        decision={ap.spec.decision}
                        rationale={ap.spec.rationale}
                        confidence={ap.spec.confidence}
                        uncertainty={ap.spec.uncertainty}
                        expectedOutcome={ap.spec.expectedOutcome}
                        evidence={ap.spec.evidence}
                      />
                    </div>
                    <div className="flex flex-col gap-3 text-xs">
                      {ap.spec.parameters && Object.keys(ap.spec.parameters).length > 0 && (
                        <div>
                          <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Parameters</div>
                          <JsonBlock value={ap.spec.parameters} />
                        </div>
                      )}
                      {ap.status.decidedBy && (
                        <div className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-2.5 text-slate-300">
                          <div className="font-medium text-slate-200">
                            {ap.status.state} by {ap.status.decidedBy} {timeAgo(ap.status.decidedAt)}
                          </div>
                          {ap.status.decisionReason && <div className="mt-0.5 text-slate-400">Note: {ap.status.decisionReason}</div>}
                          {ap.status.result && <div className="mt-1 text-slate-300">Result: {ap.status.result}</div>}
                          {ap.status.executedAt && <div className="mt-0.5 text-slate-500">Executed {fmtDateTime(ap.status.executedAt)}</div>}
                        </div>
                      )}
                      {pending && (
                        <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 p-2.5 text-amber-200/90">
                          No action has been taken. If approved, the engine applies the action above and records the result. If rejected or expired, nothing changes.
                        </div>
                      )}
                    </div>
                  </div>
                </Card>
              );
            })
          )}
        </div>
      )}

      {tab === 'policies' && (
        <div className="flex flex-col gap-4">
          {policies.error && <ErrorBox error={policies.error} onRetry={() => void policies.refetch()} />}
          {!policies.data ? (
            <Spinner />
          ) : policies.data.items.length === 0 ? (
            <Empty title="No automation policies" hint="Without an enabled policy the engine observes conditions but executes no action." action={<button type="button" className="btn btn-primary btn-sm mt-2" onClick={openNewPolicy}>New policy</button>} />
          ) : (
            <>
              <div className="rounded-lg border border-cyan-500/30 bg-cyan-500/5 px-4 py-3 text-xs text-cyan-100/90">
                <span className="font-semibold">Safety model: </span>
                actions listed under "requires approval" are detected and recorded as approval requests, never executed directly. Actions not listed there but allowed run automatically and are visible in the action history. Actions not allowed are ignored and recorded as skipped.
              </div>
              {policies.data.items.map((p) => (
                <Card
                  key={p.metadata.name}
                  title={
                    <span className="flex flex-wrap items-center gap-2">
                      {p.metadata.name}
                      <PhaseBadge value={p.spec.enabled} />
                      <Badge tone={p.spec.mode === 'enforce' ? 'cyan' : 'amber'}>{p.spec.mode}</Badge>
                      {p.metadata.labels?.['bowline.io/builtin'] === 'true' && <Badge tone="slate">built-in</Badge>}
                    </span>
                  }
                  subtitle={p.spec.description || 'No description'}
                  actions={
                    <>
                      <button type="button" className="btn btn-sm btn-primary" onClick={() => { setIsNew(false); setEditing(toForm(p)); }}>
                        Edit
                      </button>
                      <button type="button" className="btn btn-sm btn-danger" disabled={p.metadata.name === 'default'} title={p.metadata.name === 'default' ? 'Edit the default policy instead of deleting it' : undefined} onClick={() => setDeletingPolicy(p)}>
                        Delete
                      </button>
                    </>
                  }
                >
                  <dl className="grid gap-x-6 sm:grid-cols-2">
                    <KV label="Automatic actions">
                      <span className="flex flex-wrap gap-1">
                        {(p.spec.allowedActions ?? []).filter((a) => !(p.spec.requireApprovalFor ?? []).includes(a)).map((a) => (
                          <Badge key={a} tone="green">{a}</Badge>
                        ))}
                        {(p.spec.allowedActions ?? []).filter((a) => !(p.spec.requireApprovalFor ?? []).includes(a)).length === 0 && <span className="text-slate-500">none</span>}
                      </span>
                    </KV>
                    <KV label="Requires approval">
                      <span className="flex flex-wrap gap-1">
                        {(p.spec.requireApprovalFor ?? []).map((a) => (
                          <Badge key={a} tone="amber">{a}</Badge>
                        ))}
                        {(p.spec.requireApprovalFor ?? []).length === 0 && <span className="text-slate-500">none</span>}
                      </span>
                    </KV>
                    <KV label="Rate limit">{p.spec.maxActionsPerHour} actions per hour{p.spec.maxActionsPerHour === 0 ? ' (unlimited)' : ''}</KV>
                    <KV label="Crash-loop / node thresholds">{p.spec.failureThreshold ?? 3} failures · {p.spec.nodeFailureThreshold ?? 'default'} node failures</KV>
                    <KV label="Approval TTL">{p.spec.approvalTtlMinutes ?? 60} minutes</KV>
                    <KV label="Excluded namespaces">{(p.spec.excludedNamespaces ?? []).join(', ') || 'none'}</KV>
                    <KV label="Maintenance windows">
                      {(p.spec.maintenanceWindows ?? []).length === 0
                        ? 'none'
                        : (p.spec.maintenanceWindows ?? []).map((w, i) => (
                            <div key={i} className="text-xs">
                              {(w.days ?? ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']).join(',')} {w.startUtc}–{w.endUtc} UTC
                            </div>
                          ))}
                    </KV>
                    <KV label="Updated">{fmtDateTime(p.metadata.updatedAt)}</KV>
                  </dl>
                  {p.status && typeof p.status.actionsLastHour === 'number' && (
                    <div className="mt-3 text-[11px] text-slate-500">
                      Actions in the last hour: {String(p.status.actionsLastHour)} · last evaluated {timeAgo(p.status.lastEvaluatedAt as string | undefined)}
                      {p.status.inMaintenanceWindow ? ' · in maintenance window' : ''}
                    </div>
                  )}
                </Card>
              ))}
            </>
          )}
        </div>
      )}

      {tab === 'actions' && (
        <div className="flex flex-col gap-4">
          <Card bodyClass="card-body py-3">
            <div className="flex flex-wrap items-end gap-3">
              <Field label="State" className="w-48">
                <select className="input" value={actionState} onChange={(e) => setActionState(e.target.value)}>
                  <option value="">All states</option>
                  {['executed', 'pending-approval', 'failed', 'rejected', 'skipped', 'observed'].map((s) => (
                    <option key={s} value={s}>
                      {s}
                    </option>
                  ))}
                </select>
              </Field>
              <button type="button" className="btn btn-sm" onClick={() => void actions.refetch()}>
                Refresh
              </button>
            </div>
          </Card>
          {actions.error && <ErrorBox error={actions.error} onRetry={() => void actions.refetch()} />}
          {!actions.data ? (
            <Spinner />
          ) : actions.data.items.length === 0 ? (
            <Empty title="No autonomous actions recorded yet" hint="When a policy detects a recoverable condition, the detection and its decision are stored here, whether the action ran automatically, waited for approval, or was skipped." />
          ) : (
            <Card bodyClass="">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Time</th>
                      <th>Action</th>
                      <th>Target</th>
                      <th>Mode</th>
                      <th>State</th>
                      <th>Policy</th>
                      <th>Result</th>
                    </tr>
                  </thead>
                  <tbody>
                    {actions.data.items.map((a) => (
                      <tr key={a.metadata.name} className="cursor-pointer" onClick={() => setDetailAction(a)}>
                        <td className="whitespace-nowrap text-xs text-slate-400">{fmtDateTime(a.metadata.createdAt)}</td>
                        <td className="text-xs font-medium text-slate-200">{a.spec.action}</td>
                        <td className="mono text-xs text-cyan-300/90">{a.spec.targetKind}/{tail(a)}</td>
                        <td>
                          <Badge tone={a.spec.mode === 'automatic' ? 'cyan' : 'violet'}>{a.spec.mode}</Badge>
                        </td>
                        <td><PhaseBadge value={a.status.state} /></td>
                        <td className="text-xs text-slate-400">{a.spec.policy}</td>
                        <td className="max-w-[320px] truncate text-xs text-slate-400" title={a.status.result || a.status.error}>
                          {a.status.result || a.status.error || '—'}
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

      {tab === 'health' && (
        <div className="flex flex-col gap-4">
          {health.error ? (
            <ErrorBox error={health.error} />
          ) : !health.data ? (
            <Spinner />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <Stat label="Enabled policies" value={health.data.enabledPolicies} tone={health.data.enabledPolicies > 0 ? 'green' : 'amber'} />
                <Stat label="Pending approvals" value={health.data.pendingApprovals} tone={health.data.pendingApprovals > 0 ? 'amber' : 'slate'} hint={<Link to="/automation" className="hover:underline">review in the Approvals tab</Link>} />
                <Stat label="Actions last hour" value={health.data.actionsLastHour} tone="cyan" />
                <Stat label="Evaluation interval" value={`${health.data.evaluationIntervalSeconds}s`} hint={`last evaluated ${timeAgo(health.data.lastEvaluatedAt)}`} />
              </div>
              <Card title="Detections the engine evaluates" subtitle="Each evaluation cycle (every 5 seconds) checks these conditions against the enabled policies.">
                <ul className="list-disc space-y-1.5 pl-5 text-sm text-slate-300">
                  <li>An allocation with restartPolicy Never failed and is not scheduled: propose rescheduling it (automatic if allowed and not in requireApprovalFor).</li>
                  <li>A node is NotReady: propose cordoning it (approval by default).</li>
                  <li>A node's measured CPU or memory usage is 90% or higher: propose draining it (approval by default).</li>
                  <li>A workload's allocation crashed at least failureThreshold times in the window: propose restarting the workload (approval by default).</li>
                </ul>
                <p className="mt-3 text-xs text-slate-500">
                  Rate limits, maintenance windows, excluded namespaces and observe-only mode are all enforced before an action becomes automatic. Every evaluation result is persisted, and pending approvals expire automatically.
                </p>
              </Card>
              <Card title="Raw health response">
                <JsonBlock value={health.data} />
              </Card>
            </>
          )}
        </div>
      )}

      {/* Policy editor */}
      <Modal open={editing !== null} title={isNew ? 'New automation policy' : `Edit policy ${editing?.name ?? ''}`} onClose={() => setEditing(null)} wide>
        {editing && (
          <div className="flex flex-col gap-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label="Name">
                <input className="input" value={editing.name} disabled={!isNew} onChange={(e) => setEditing({ ...editing, name: e.target.value })} placeholder="maintenance-hours" />
              </Field>
              <div className="flex items-end gap-4">
                <label className="flex cursor-pointer items-center gap-2 text-sm text-slate-200">
                  <input type="checkbox" checked={editing.enabled} onChange={(e) => setEditing({ ...editing, enabled: e.target.checked })} />
                  Enabled
                </label>
                <label className="flex cursor-pointer items-center gap-2 text-sm text-slate-200">
                  <select className="input w-auto" value={editing.mode} onChange={(e) => setEditing({ ...editing, mode: e.target.value as 'enforce' | 'observe' })}>
                    <option value="enforce">enforce</option>
                    <option value="observe">observe (record only)</option>
                  </select>
                </label>
              </div>
            </div>
            <Field label="Allowed actions" hint="Click to toggle. Actions that are not allowed are never executed.">
              <CheckList options={ALL_ACTIONS} selected={editing.allowedActions} onChange={(next) => setEditing({ ...editing, allowedActions: next, requireApprovalFor: editing.requireApprovalFor.filter((a) => next.includes(a)) })} />
            </Field>
            <Field label="Requires operator approval" hint="These actions produce approval requests instead of running automatically.">
              <CheckList options={editing.allowedActions} selected={editing.requireApprovalFor} onChange={(next) => setEditing({ ...editing, requireApprovalFor: next })} />
            </Field>
            <div className="grid gap-3 sm:grid-cols-3">
              <Field label="Max actions per hour" hint="0 means unlimited.">
                <input className="input" type="number" min={0} value={editing.maxActionsPerHour} onChange={(e) => setEditing({ ...editing, maxActionsPerHour: e.target.value })} />
              </Field>
              <Field label="Crash-loop threshold">
                <input className="input" type="number" min={1} value={editing.failureThreshold} onChange={(e) => setEditing({ ...editing, failureThreshold: e.target.value })} />
              </Field>
              <Field label="Approval TTL (minutes)">
                <input className="input" type="number" min={1} value={editing.approvalTtlMinutes} onChange={(e) => setEditing({ ...editing, approvalTtlMinutes: e.target.value })} />
              </Field>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label="Excluded namespaces" hint="Comma-separated; actions never touch these namespaces.">
                <input className="input mono" value={editing.excludedNamespaces} onChange={(e) => setEditing({ ...editing, excludedNamespaces: e.target.value })} placeholder="kube-system, test" />
              </Field>
              <Field label="Description">
                <input className="input" value={editing.description} onChange={(e) => setEditing({ ...editing, description: e.target.value })} />
              </Field>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11px] text-slate-500">Updates use optimistic concurrency: the policy's resourceVersion must still match, otherwise the save fails with a conflict.</span>
              <div className="flex gap-2">
                <button type="button" className="btn" onClick={() => setEditing(null)}>
                  Cancel
                </button>
                <button type="button" className="btn btn-primary" disabled={saving} onClick={() => void savePolicy()}>
                  {saving ? 'Saving…' : isNew ? 'Create policy' : 'Save changes'}
                </button>
              </div>
            </div>
          </div>
        )}
      </Modal>

      <Modal open={deletingPolicy !== null} title={`Delete policy ${deletingPolicy?.metadata.name ?? ''}`} onClose={() => setDeletingPolicy(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">Deleting a policy stops any autonomous action it allows. Pending approvals created by it remain reviewable but you may want to reject them.</p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeletingPolicy(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={saving} onClick={() => void removePolicy()}>
              Delete policy
            </button>
          </div>
        </div>
      </Modal>

      {/* Approve / reject modal */}
      <Modal open={deciding !== null} title={deciding?.action === 'approve' ? 'Approve and execute' : 'Reject approval request'} onClose={() => setDeciding(null)}>
        {deciding && (
          <div className="flex flex-col gap-3">
            <div className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-3 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <Badge tone="violet">{deciding.approval.spec.action}</Badge>
                <span className="mono text-cyan-300">{tail(deciding.approval)}</span>
                <PhaseBadge value={deciding.approval.status.state} />
              </div>
              <p className="mt-2 text-xs text-slate-400">{deciding.approval.spec.decision}</p>
              <p className="mt-1 text-xs text-slate-500">Requested by {deciding.approval.spec.requestedBy}. {deciding.action === 'approve' ? 'Approving executes this action immediately and records the result.' : 'Rejecting changes nothing and closes the request.'}</p>
            </div>
            <Field label="Decision note" hint={deciding.action === 'approve' ? 'Optional note stored with the approval and audit record.' : 'Optional reason; defaults to "rejected by operator".'}>
              <textarea className="input min-h-[70px]" value={decisionReason} onChange={(e) => setDecisionReason(e.target.value)} placeholder={deciding.action === 'approve' ? 'Approved: node needs maintenance' : 'Not now: waiting for a maintenance window'} />
            </Field>
            <div className="flex justify-end gap-2">
              <button type="button" className="btn" onClick={() => setDeciding(null)}>
                Cancel
              </button>
              <button type="button" className={`btn ${deciding.action === 'approve' ? 'btn-primary' : 'btn-danger'}`} disabled={decisionBusy} onClick={() => void submitDecision()}>
                {decisionBusy ? 'Submitting…' : deciding.action === 'approve' ? 'Approve & execute' : 'Reject request'}
              </button>
            </div>
          </div>
        )}
      </Modal>

      {/* Action detail modal */}
      <Modal open={detailAction !== null} title={`Action ${detailAction?.spec.action ?? ''}`} onClose={() => setDetailAction(null)} wide>
        {detailAction && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone="violet">{detailAction.spec.action}</Badge>
              <span className="mono text-cyan-300">{detailAction.spec.targetKind}/{tail(detailAction)}</span>
              <Badge tone={detailAction.spec.mode === 'automatic' ? 'cyan' : 'violet'}>{detailAction.spec.mode}</Badge>
              <PhaseBadge value={detailAction.status.state} />
              <span className="ml-auto text-xs text-slate-500">{fmtDateTime(detailAction.metadata.createdAt)}</span>
            </div>
            <DecisionBlock
              observed={detailAction.spec.observed}
              decision={detailAction.spec.decision}
              rationale={detailAction.spec.rationale}
              confidence={detailAction.spec.confidence}
              uncertainty={detailAction.spec.uncertainty}
              expectedOutcome={detailAction.spec.expectedOutcome}
              evidence={detailAction.spec.evidence}
            />
            <dl className="grid gap-x-6 sm:grid-cols-2">
              <KV label="Policy">{detailAction.spec.policy}</KV>
              <KV label="Trigger">{detailAction.spec.trigger || '—'}</KV>
              <KV label="State">{detailAction.status.state}</KV>
              <KV label="Approval">{detailAction.status.approval || '—'}</KV>
              <KV label="Executed at">{fmtDateTime(detailAction.status.executedAt)}</KV>
              <KV label="Result">{detailAction.status.result || detailAction.status.error || '—'}</KV>
            </dl>
            {detailAction.spec.parameters && Object.keys(detailAction.spec.parameters).length > 0 && (
              <div>
                <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Parameters</div>
                <JsonBlock value={detailAction.spec.parameters} />
              </div>
            )}
          </div>
        )}
      </Modal>

      {/* Approval detail modal */}
      <Modal open={detailApproval !== null} title={`Approval ${detailApproval?.metadata.name ?? ''}`} onClose={() => setDetailApproval(null)} wide>
        {detailApproval && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone="violet">{detailApproval.spec.action}</Badge>
              <span className="mono text-cyan-300">{detailApproval.spec.targetKind}/{tail(detailApproval)}</span>
              <PhaseBadge value={detailApproval.status.state} />
              <span className="ml-auto text-xs text-slate-500">created {fmtDateTime(detailApproval.metadata.createdAt)} · expires {fmtDateTime(detailApproval.spec.expiresAt)}</span>
            </div>
            <DecisionBlock
              observed={detailApproval.spec.observed}
              decision={detailApproval.spec.decision}
              rationale={detailApproval.spec.rationale}
              confidence={detailApproval.spec.confidence}
              uncertainty={detailApproval.spec.uncertainty}
              expectedOutcome={detailApproval.spec.expectedOutcome}
              evidence={detailApproval.spec.evidence}
            />
            <dl className="grid gap-x-6 sm:grid-cols-2">
              <KV label="Requested by">{detailApproval.spec.requestedBy}</KV>
              <KV label="Trigger">{detailApproval.spec.trigger || '—'}</KV>
              <KV label="Decided by">{detailApproval.status.decidedBy || '—'}</KV>
              <KV label="Decided at">{fmtDateTime(detailApproval.status.decidedAt)}</KV>
              <KV label="Decision reason">{detailApproval.status.decisionReason || '—'}</KV>
              <KV label="Result">{detailApproval.status.result || '—'}</KV>
            </dl>
            {detailApproval.spec.parameters && Object.keys(detailApproval.spec.parameters).length > 0 && (
              <div>
                <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Parameters</div>
                <JsonBlock value={detailApproval.spec.parameters} />
              </div>
            )}
          </div>
        )}
      </Modal>
    </div>
  );
}
