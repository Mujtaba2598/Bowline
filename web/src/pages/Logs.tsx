import { useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { type Allocation, type Workload } from '../api';
import { useApi } from '../hooks';
import { LogViewer } from '../components/LogViewer';
import { Badge, Card, Field, PageHeader } from '../components/ui';

export default function Logs() {
  const [params, setParams] = useSearchParams();
  const workloads = useApi<{ items: Workload[] }>(['workloads'], '/api/v1/workloads', 15000);
  const [mode, setMode] = useState<'workload' | 'allocation'>(params.get('allocation') ? 'allocation' : 'workload');
  const [workload, setWorkload] = useState(params.get('workload') ?? '');
  const [allocation, setAllocation] = useState(params.get('allocation') ?? '');
  const wlList = useMemo(() => workloads.data?.items ?? [], [workloads.data]);

  const allocs = useApi<{ items: Allocation[] }>(['allocations', 'all'], mode === 'allocation' ? '/api/v1/allocations' : null, 8000);

  useEffect(() => {
    if (mode === 'workload' && !workload && wlList.length > 0) {
      setWorkload(`${wlList[0].metadata.namespace}/${wlList[0].metadata.name}`);
    }
  }, [wlList, workload, mode]);

  useEffect(() => {
    const next = new URLSearchParams();
    if (mode === 'workload' && workload) next.set('workload', workload);
    if (mode === 'allocation' && allocation) next.set('allocation', allocation);
    setParams(next, { replace: true });
  }, [mode, workload, allocation, setParams]);

  const wlParts = workload ? (workload.includes('/') ? workload.split('/') : ['default', workload]) : ['', ''];
  const alParts = allocation ? (allocation.includes('/') ? allocation.split('/') : ['default', allocation]) : ['', ''];

  return (
    <div>
      <PageHeader
        title="Logs"
        subtitle="stdout, stderr and runtime system lines shipped by agents and stored with retention limits. Follow mode streams new lines live over HTTP without polling."
      />
      <Card className="mb-4" bodyClass="card-body">
        <div className="mb-3 flex gap-1">
          <button type="button" className={`btn btn-sm ${mode === 'workload' ? 'btn-primary' : ''}`} onClick={() => setMode('workload')}>
            By workload
          </button>
          <button type="button" className={`btn btn-sm ${mode === 'allocation' ? 'btn-primary' : ''}`} onClick={() => setMode('allocation')}>
            By allocation
          </button>
        </div>
        {mode === 'workload' ? (
          <div className="flex flex-wrap items-end gap-3">
            <Field label="Workload" className="min-w-[240px]">
              <select className="input" value={workload} onChange={(e) => setWorkload(e.target.value)}>
                {wlList.length === 0 && <option value="">No workloads yet</option>}
                {wlList.map((w) => (
                  <option key={`${w.metadata.namespace}/${w.metadata.name}`} value={`${w.metadata.namespace}/${w.metadata.name}`}>
                    {w.metadata.namespace}/{w.metadata.name}
                  </option>
                ))}
              </select>
            </Field>
            <span className="pb-2 text-xs text-slate-500">Shows lines from every replica of the workload, newest tail first.</span>
          </div>
        ) : (
          <div className="flex flex-wrap items-end gap-3">
            <Field label="Allocation" className="min-w-[240px]">
              <select className="input" value={allocation} onChange={(e) => setAllocation(e.target.value)}>
                <option value="">Select an allocation…</option>
                {(allocs.data?.items ?? []).map((a) => (
                  <option key={`${a.metadata.namespace}/${a.metadata.name}`} value={`${a.metadata.namespace}/${a.metadata.name}`}>
                    {a.metadata.namespace}/{a.metadata.name} ({a.status.phase})
                  </option>
                ))}
              </select>
            </Field>
            <span className="pb-2 text-xs text-slate-500">Shows lines of one replica attempt, including restarts under the same allocation name.</span>
          </div>
        )}
      </Card>

      {mode === 'workload' ? (
        workload ? (
          <Card
            title={
              <span className="flex items-center gap-2">
                Logs of <span className="mono text-cyan-300">{workload}</span>
              </span>
            }
            actions={<Badge tone="slate">retention: last lines per allocation</Badge>}
          >
            <LogViewer workload={wlParts[1]} namespace={wlParts[0]} />
          </Card>
        ) : (
          <Card>
            <p className="text-sm text-slate-500">Create a workload to see its logs here.</p>
          </Card>
        )
      ) : allocation ? (
        <Card
          title={
            <span className="flex items-center gap-2">
              Logs of <span className="mono text-cyan-300">{allocation}</span>
            </span>
          }
          actions={<Badge tone="slate">single allocation</Badge>}
        >
          <LogViewer allocation={alParts[1]} namespace={alParts[0]} />
        </Card>
      ) : (
        <Card>
          <p className="text-sm text-slate-500">Choose an allocation to see its logs.</p>
        </Card>
      )}
    </div>
  );
}
