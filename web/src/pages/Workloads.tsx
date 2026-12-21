import { useMemo, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api, type Workload } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, Field, Modal, PageHeader, PhaseBadge, Spinner, useToast } from '../components/ui';
import { fmtCPU, fmtBytes, parseCPU, parseMemory, splitCommandLine, timeAgo } from '../format';

interface CreateForm {
  name: string;
  runtime: 'process' | 'docker';
  image: string;
  command: string;
  replicas: string;
  cpu: string;
  memory: string;
  restartPolicy: string;
  nodeSelector: string;
  description: string;
}

const EMPTY_FORM: CreateForm = {
  name: '',
  runtime: 'process',
  image: '',
  command: '',
  replicas: '1',
  cpu: '100m',
  memory: '64Mi',
  restartPolicy: 'Always',
  nodeSelector: '',
  description: '',
};

function parseSelector(input: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of input.split(',').map((p) => p.trim()).filter(Boolean)) {
    const idx = part.indexOf('=');
    if (idx > 0) out[part.slice(0, idx).trim()] = part.slice(idx + 1).trim();
  }
  return out;
}

export default function Workloads() {
  const toast = useToast();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const workloads = useApi<{ items: Workload[] }>(['workloads'], '/api/v1/workloads', 4000);
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState<CreateForm>(EMPTY_FORM);
  const [busy, setBusy] = useState(false);
  const [scaling, setScaling] = useState<Workload | null>(null);
  const [scaleTo, setScaleTo] = useState('1');
  const [deleting, setDeleting] = useState<Workload | null>(null);

  const set = <K extends keyof CreateForm>(key: K, value: CreateForm[K]) => setForm((f) => ({ ...f, [key]: value }));
  const refresh = () => void qc.invalidateQueries({ queryKey: ['workloads'] });

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    const items = workloads.data?.items ?? [];
    if (!q) return items;
    return items.filter((w) => w.metadata.name.toLowerCase().includes(q) || (w.status.message ?? '').toLowerCase().includes(q) || w.spec.runtime.includes(q));
  }, [workloads.data, search]);

  const create = async () => {
    const name = form.name.trim();
    if (!/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(name)) {
      toast.err(new Error('Name must contain lowercase letters, digits and dashes only.'));
      return;
    }
    const replicas = Number(form.replicas);
    if (!Number.isInteger(replicas) || replicas < 0) {
      toast.err(new Error('Replicas must be a non-negative integer.'));
      return;
    }
    const cpu = parseCPU(form.cpu);
    const mem = parseMemory(form.memory);
    if (!Number.isFinite(cpu) || cpu <= 0) {
      toast.err(new Error('CPU must be a positive quantity like 100m or 1.'));
      return;
    }
    if (!Number.isFinite(mem) || mem <= 0) {
      toast.err(new Error('Memory must be a positive quantity like 64Mi or 1Gi.'));
      return;
    }
    if (form.runtime === 'docker' && !form.image.trim()) {
      toast.err(new Error('Docker workloads need an image.'));
      return;
    }
    if (form.runtime === 'process' && !form.command.trim()) {
      toast.err(new Error('Process workloads need a command.'));
      return;
    }
    const resources = { requests: { cpuMilli: cpu, memoryBytes: mem }, limits: { cpuMilli: cpu, memoryBytes: mem } };
    const body: Record<string, unknown> = {
      apiVersion: 'bowline.io/v1',
      kind: 'Workload',
      metadata: { name, namespace: 'default' },
      spec: {
        runtime: form.runtime,
        replicas,
        restartPolicy: form.restartPolicy,
        resources,
        description: form.description.trim() || undefined,
        nodeSelector: Object.keys(parseSelector(form.nodeSelector)).length > 0 ? parseSelector(form.nodeSelector) : undefined,
        image: form.runtime === 'docker' ? form.image.trim() : undefined,
        command: form.runtime === 'process' ? splitCommandLine(form.command) : undefined,
      },
    };
    setBusy(true);
    try {
      await api<Workload>('/api/v1/workloads', { method: 'POST', body });
      toast.ok(`Workload ${name} created`);
      setCreateOpen(false);
      setForm(EMPTY_FORM);
      refresh();
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const scale = async () => {
    if (!scaling) return;
    const n = Number(scaleTo);
    if (!Number.isInteger(n) || n < 0) {
      toast.err(new Error('Replicas must be a non-negative integer.'));
      return;
    }
    setBusy(true);
    try {
      await api(`/api/v1/workloads/${scaling.metadata.namespace}/${scaling.metadata.name}/scale`, { method: 'POST', body: { replicas: n } });
      toast.ok(`Workload ${scaling.metadata.name} scaled to ${n}`);
      setScaling(null);
      refresh();
      void qc.invalidateQueries({ queryKey: ['allocations'] });
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setBusy(true);
    try {
      const res = await api<{ allocationsRemoved?: number }>(`/api/v1/workloads/${deleting.metadata.namespace}/${deleting.metadata.name}`, { method: 'DELETE' });
      toast.ok(`Workload ${deleting.metadata.name} deleted (${res?.allocationsRemoved ?? 0} allocations removed)`);
      setDeleting(null);
      refresh();
      void qc.invalidateQueries({ queryKey: ['allocations'] });
    } catch (err) {
      toast.err(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader
        title="Workloads"
        subtitle="A workload is the desired state: runtime, command or image, replicas, resources and placement rules. The controller creates one allocation per replica and drives it to Running."
        actions={
          <>
            <input className="input w-48" placeholder="Filter workloads…" value={search} onChange={(e) => setSearch(e.target.value)} />
            <button type="button" className="btn btn-primary btn-sm" onClick={() => setCreateOpen(true)}>
              New workload
            </button>
          </>
        }
      />
      {workloads.error && <ErrorBox error={workloads.error} onRetry={() => void workloads.refetch()} />}
      {!workloads.data ? (
        <Spinner />
      ) : filtered.length === 0 ? (
        <Empty
          title={workloads.data.items.length === 0 ? 'No workloads yet' : 'No workloads match the filter'}
          hint={
            workloads.data.items.length === 0
              ? 'Create a workload with the "New workload" button. The process runtime runs any command directly on a node without Docker; the docker runtime runs containers where a Docker daemon is reachable.'
              : undefined
          }
          action={
            workloads.data.items.length === 0 ? (
              <button type="button" className="btn btn-primary btn-sm mt-2" onClick={() => setCreateOpen(true)}>
                New workload
              </button>
            ) : undefined
          }
        />
      ) : (
        <Card bodyClass="">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Phase</th>
                  <th>Runtime</th>
                  <th>Replicas</th>
                  <th>Restarts</th>
                  <th>Requests</th>
                  <th>Age</th>
                  <th>Message</th>
                  <th className="text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((w) => (
                  <tr key={`${w.metadata.namespace}/${w.metadata.name}`}>
                    <td>
                      <Link to={`/workloads/${w.metadata.namespace}/${w.metadata.name}`} className="font-medium text-cyan-300 hover:underline">
                        {w.metadata.name}
                      </Link>
                      <div className="text-[11px] text-slate-500">{w.metadata.namespace}</div>
                    </td>
                    <td>
                      <PhaseBadge value={w.status.phase} />
                    </td>
                    <td className="mono">{w.spec.runtime}</td>
                    <td className="tabular-nums">
                      {w.status.readyReplicas ?? 0}/{w.spec.replicas}
                      <div className="text-[11px] text-slate-500">running {w.status.runningReplicas ?? 0}</div>
                    </td>
                    <td className="tabular-nums">{w.status.restartsTotal ?? 0}</td>
                    <td className="mono text-[11px] text-slate-400">
                      {fmtCPU(w.spec.resources.requests.cpuMilli)} · {fmtBytes(w.spec.resources.requests.memoryBytes)}
                    </td>
                    <td className="text-xs text-slate-400">{timeAgo(w.metadata.createdAt)}</td>
                    <td className="max-w-[260px] truncate text-xs text-slate-400" title={w.status.message}>
                      {w.status.message ?? '—'}
                    </td>
                    <td>
                      <div className="flex justify-end gap-1.5">
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => {
                            setScaling(w);
                            setScaleTo(String(w.spec.replicas));
                          }}
                        >
                          Scale
                        </button>
                        <button type="button" className="btn btn-sm btn-danger" onClick={() => setDeleting(w)}>
                          Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      <Modal open={createOpen} title="New workload" onClose={() => setCreateOpen(false)} wide>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label="Name">
            <input className="input" value={form.name} onChange={(e) => set('name', e.target.value)} placeholder="web-api" />
          </Field>
          <Field label="Runtime" hint="process runs a command directly on the node; docker runs a container image.">
            <select className="input" value={form.runtime} onChange={(e) => set('runtime', e.target.value as CreateForm['runtime'])}>
              <option value="process">process</option>
              <option value="docker">docker</option>
            </select>
          </Field>
          {form.runtime === 'docker' ? (
            <Field label="Image" className="sm:col-span-2">
              <input className="input" value={form.image} onChange={(e) => set('image', e.target.value)} placeholder="nginx:1.27-alpine" />
            </Field>
          ) : (
            <Field label="Command" hint="Quotes are honoured, e.g. sh -c 'while true; do date; sleep 5; done'" className="sm:col-span-2">
              <input className="input mono" value={form.command} onChange={(e) => set('command', e.target.value)} placeholder="sh -c 'echo hello; sleep 3600'" />
            </Field>
          )}
          <Field label="Replicas">
            <input className="input" type="number" min={0} value={form.replicas} onChange={(e) => set('replicas', e.target.value)} />
          </Field>
          <Field label="Restart policy">
            <select className="input" value={form.restartPolicy} onChange={(e) => set('restartPolicy', e.target.value)}>
              <option value="Always">Always</option>
              <option value="OnFailure">OnFailure</option>
              <option value="Never">Never</option>
            </select>
          </Field>
          <Field label="CPU request / limit" hint="Examples: 100m, 500m, 1">
            <input className="input" value={form.cpu} onChange={(e) => set('cpu', e.target.value)} />
          </Field>
          <Field label="Memory request / limit" hint="Examples: 64Mi, 512Mi, 1Gi">
            <input className="input" value={form.memory} onChange={(e) => set('memory', e.target.value)} />
          </Field>
          <Field label="Node selector" hint="Optional key=value pairs separated by commas. The node must carry these labels." className="sm:col-span-2">
            <input className="input mono" value={form.nodeSelector} onChange={(e) => set('nodeSelector', e.target.value)} placeholder="topology.bowline.io/zone=eu-central" />
          </Field>
          <Field label="Description" className="sm:col-span-2">
            <input className="input" value={form.description} onChange={(e) => set('description', e.target.value)} />
          </Field>
        </div>
        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <span className="text-[11px] text-slate-500">The scheduler places replicas on Ready nodes that have the runtime and enough free capacity.</span>
          <div className="flex gap-2">
            <button type="button" className="btn" onClick={() => setCreateOpen(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void create()}>
              {busy ? 'Creating…' : 'Create workload'}
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={scaling !== null} title={`Scale ${scaling?.metadata.name ?? ''}`} onClose={() => setScaling(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-xs text-slate-400">
            Scaling up creates new allocations that the scheduler places on feasible nodes. Scaling to 0 keeps the workload definition and removes all allocations.
          </p>
          <Field label="Replicas">
            <input className="input" type="number" min={0} value={scaleTo} onChange={(e) => setScaleTo(e.target.value)} autoFocus />
          </Field>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setScaling(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void scale()}>
              Apply scale
            </button>
          </div>
        </div>
      </Modal>

      <Modal open={deleting !== null} title={`Delete ${deleting?.metadata.name ?? ''}`} onClose={() => setDeleting(null)}>
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-300">
            Deleting the workload stops all of its allocations on the nodes (processes are terminated, containers removed) and removes its definition. Log lines and events stay in
            history until they age out.
          </p>
          <div className="flex justify-end gap-2">
            <button type="button" className="btn" onClick={() => setDeleting(null)}>
              Cancel
            </button>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => void remove()}>
              Delete workload
            </button>
          </div>
        </div>
      </Modal>

      <span className="hidden">
        <button type="button" onClick={() => navigate('/workloads')}>
          <Badge>noop</Badge>
        </button>
      </span>
    </div>
  );
}
