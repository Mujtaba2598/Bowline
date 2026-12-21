import { type Cluster, type Node } from '../api';
import { useApi } from '../hooks';
import { Badge, Card, Empty, ErrorBox, PageHeader, PhaseBadge, Spinner } from '../components/ui';

interface RuntimeOverviewResponse {
  runtimes: {
    name: string;
    description: string;
    implemented: boolean;
    availableNodes: number;
    unavailableNodes: number;
    nodesWithoutRuntime: number;
    nodes: { node: string; available: boolean; version?: string; message?: string }[];
  }[];
  interface: { package: string; type: string; methods: string[]; note: string };
}

export default function Runtime() {
  const runtime = useApi<RuntimeOverviewResponse>(['runtime'], '/api/v1/runtime', 8000);
  const nodes = useApi<{ items: Node[] }>(['nodes'], '/api/v1/nodes', 8000);
  const clusters = useApi<{ items: Cluster[] }>(['clusters'], '/api/v1/clusters', 15000);

  return (
    <div>
      <PageHeader
        title="Runtime"
        subtitle="Runtimes are the execution backends available on nodes. The agent probes each runtime on start and every 30 seconds and reports its availability. The scheduler only places a workload on a node where its runtime is available."
      />
      {runtime.error && <ErrorBox error={runtime.error} onRetry={() => void runtime.refetch()} />}
      {!runtime.data ? (
        <Spinner />
      ) : (
        <>
          <div className="grid gap-4 lg:grid-cols-2">
            {runtime.data.runtimes.map((rt) => (
              <Card
                key={rt.name}
                title={
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="mono">{rt.name}</span>
                    {rt.availableNodes > 0 ? <Badge tone="green">available on {rt.availableNodes} node(s)</Badge> : <Badge tone="amber">not available on any node</Badge>}
                    {rt.nodesWithoutRuntime > 0 && <Badge tone="slate">{rt.nodesWithoutRuntime} node(s) do not report it</Badge>}
                  </span>
                }
                subtitle={rt.description}
              >
                {rt.nodes.length === 0 ? (
                  <Empty title="No node reports this runtime" hint="Start bowline-agent with this runtime enabled (--runtimes process,docker) and make sure the runtime is installed on the host." />
                ) : (
                  <ul className="flex flex-col gap-1.5">
                    {rt.nodes.map((n) => (
                      <li key={n.node} className="flex flex-wrap items-center gap-2 rounded-lg border border-ink-700/60 bg-ink-950/50 px-3 py-2 text-xs">
                        <span className="font-medium text-slate-200">{n.node}</span>
                        <PhaseBadge value={n.available} />
                        <span className="text-slate-500">{n.version || 'no version'}</span>
                        {n.message && <span className="w-full text-slate-400">{n.message}</span>}
                      </li>
                    ))}
                  </ul>
                )}
                {rt.unavailableNodes > 0 && <p className="mt-2 text-[11px] text-amber-200/80">{rt.unavailableNodes} node(s) report this runtime as unavailable. Workloads using it are not scheduled there.</p>}
              </Card>
            ))}
          </div>

          <div className="mt-4 grid gap-4 lg:grid-cols-2">
            <Card title="Runtime interface" subtitle={`${runtime.data.interface.package}.${runtime.data.interface.type}`}>
              <ul className="flex flex-wrap gap-2">
                {runtime.data.interface.methods.map((m) => (
                  <li key={m} className="badge badge-cyan mono">
                    {m}
                  </li>
                ))}
              </ul>
              <p className="mt-3 text-xs text-slate-400">{runtime.data.interface.note}</p>
              <p className="mt-2 text-xs text-slate-500">
                GPU capacity is detected from <code className="mono">nvidia-smi</code> when present and reported as capacity; GPU limits are not enforced by the process or docker runtime yet.
                The process runtime relies on /proc for usage metrics and runs on Linux/POSIX hosts. Docker workloads require a reachable Docker daemon and the <code className="mono">docker</code> CLI.
              </p>
            </Card>
            <Card title="Nodes and clusters" subtitle="Quick reference of where workloads can run">
              {nodes.error || clusters.error ? (
                <ErrorBox error={nodes.error ?? clusters.error} />
              ) : !nodes.data || !clusters.data ? (
                <Spinner />
              ) : (
                <div className="flex flex-col gap-4">
                  <div>
                    <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Nodes</div>
                    {nodes.data.items.length === 0 ? (
                      <p className="text-sm text-slate-500">No nodes registered.</p>
                    ) : (
                      <ul className="flex flex-col gap-1">
                        {nodes.data.items.map((n) => (
                          <li key={n.metadata.name} className="flex flex-wrap items-center gap-2 text-xs">
                            <span className="font-medium text-slate-200">{n.metadata.name}</span>
                            <PhaseBadge value={n.status.phase} />
                            {(n.status.runtimes ?? []).map((r) => (
                              <Badge key={r.name} tone={r.available ? 'green' : 'slate'}>
                                {r.name} {r.available ? '✓' : '✗'}
                              </Badge>
                            ))}
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                  <div>
                    <div className="mb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-500">Clusters</div>
                    <div className="flex flex-wrap gap-2">
                      {clusters.data.items.map((c) => (
                        <Badge key={c.metadata.name} tone="cyan">
                          {c.metadata.name}: {c.status.readyNodes ?? 0}/{c.status.nodeCount ?? 0} ready
                        </Badge>
                      ))}
                    </div>
                  </div>
                </div>
              )}
            </Card>
          </div>
        </>
      )}
    </div>
  );
}
