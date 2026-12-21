import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, qs, streamNDJSON, type LogLine } from '../api';
import { errorMessage, fmtTime } from '../format';
import { Badge, Empty, Spinner } from './ui';

export interface LogViewerProps {
  workload?: string;
  allocation?: string;
  namespace?: string;
  node?: string;
  defaultTail?: number;
  compact?: boolean;
}

/**
 * Log viewer backed by /api/v1/logs (snapshot) and /api/v1/logs/stream
 * (follow). The stream first sends the tail of the existing log and then
 * keeps sending new lines as allocations write them.
 */
export function LogViewer({ workload, allocation, namespace, node, defaultTail = 200, compact }: LogViewerProps) {
  const [tail, setTail] = useState(defaultTail);
  const [follow, setFollow] = useState(false);
  const [lines, setLines] = useState<LogLine[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [search, setSearch] = useState('');
  const [streamState, setStreamState] = useState<'idle' | 'live' | 'ended'>('idle');
  const [nonce, setNonce] = useState(0);
  const bottomRef = useRef<HTMLDivElement | null>(null);

  const filter = useMemo(() => ({ workload, allocation, namespace, node }), [workload, allocation, namespace, node]);

  const reload = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await api<{ items: LogLine[] }>(`/api/v1/logs${qs({ ...filter, tail, limit: Math.max(tail, 500) })}`);
      setLines(res.items ?? []);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [filter, tail]);

  useEffect(() => {
    if (follow) return;
    setStreamState('idle');
    void reload();
  }, [follow, reload, nonce]);

  useEffect(() => {
    if (!follow) return;
    const ctrl = new AbortController();
    let stopped = false;
    setLines([]);
    setError('');
    setStreamState('live');
    streamNDJSON(
      `/api/v1/logs/stream${qs({ ...filter, tail })}`,
      (obj) => {
        if (stopped) return;
        const line = obj as unknown as LogLine;
        if (!line || typeof line.message !== 'string') return;
        setLines((cur) => {
          const next = [...cur, line];
          return next.length > 2000 ? next.slice(next.length - 2000) : next;
        });
      },
      ctrl.signal,
    )
      .then(() => {
        if (!stopped) setStreamState('ended');
      })
      .catch((err: unknown) => {
        if (stopped || (err as Error).name === 'AbortError') return;
        setError(errorMessage(err));
        setStreamState('ended');
      });
    return () => {
      stopped = true;
      ctrl.abort();
    };
  }, [follow, filter, tail]);

  useEffect(() => {
    if (follow && bottomRef.current && typeof bottomRef.current.scrollIntoView === 'function') {
      bottomRef.current.scrollIntoView({ block: 'end' });
    }
  }, [lines, follow]);

  const visible = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return lines;
    return lines.filter((l) => l.message.toLowerCase().includes(q) || l.allocation.toLowerCase().includes(q));
  }, [lines, search]);

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <select className="input w-auto" value={tail} onChange={(e) => setTail(Number(e.target.value))} aria-label="Tail size">
          <option value={100}>Last 100</option>
          <option value={200}>Last 200</option>
          <option value={500}>Last 500</option>
          <option value={1000}>Last 1000</option>
        </select>
        <button type="button" className={`btn btn-sm ${follow ? 'btn-primary' : ''}`} onClick={() => setFollow((v) => !v)}>
          {follow ? '■ Stop following' : '▶ Follow live'}
        </button>
        <button type="button" className="btn btn-sm" onClick={() => setNonce((n) => n + 1)}>
          Refresh
        </button>
        <input className="input w-auto min-w-[160px] flex-1 sm:max-w-xs" placeholder="Filter lines…" value={search} onChange={(e) => setSearch(e.target.value)} />
        {follow && <Badge tone={streamState === 'live' ? 'green' : streamState === 'ended' ? 'amber' : 'slate'}>{streamState === 'live' ? 'live stream' : streamState}</Badge>}
        <span className="ml-auto text-[11px] text-slate-500">
          {visible.length} of {lines.length} lines
        </span>
      </div>
      {error && <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">{error}</div>}
      <div className={`overflow-y-auto rounded-lg border border-ink-700/60 bg-ink-950/90 ${compact ? 'h-64' : 'max-h-[520px] min-h-[180px]'}`}>
        {loading && lines.length === 0 ? (
          <Spinner label="Loading logs…" />
        ) : visible.length === 0 ? (
          <Empty
            title={lines.length === 0 ? 'No log lines yet' : 'No lines match the filter'}
            hint={lines.length === 0 ? 'Allocations ship stdout/stderr to the control plane while they run. Start a workload or wait for its first output.' : undefined}
          />
        ) : (
          <div className="divide-y divide-ink-900/80">
            {visible.map((l, i) => (
              <div key={`${l.id ?? 'x'}-${i}`} className="flex gap-2 px-3 py-1 font-mono text-[11.5px] leading-5 hover:bg-ink-900/60">
                <span className="shrink-0 text-slate-600">{fmtTime(l.timestamp)}</span>
                {!allocation && <span className="shrink-0 text-cyan-500/80">{l.allocation.replace(/^.*?(\d+)$/, 'r$1')}</span>}
                <span className={`shrink-0 uppercase ${l.stream === 'stderr' ? 'text-rose-400' : l.stream === 'system' ? 'text-cyan-400' : 'text-slate-500'}`}>{l.stream}</span>
                <span className="whitespace-pre-wrap break-all text-slate-200">{l.message}</span>
              </div>
            ))}
            <div ref={bottomRef} />
          </div>
        )}
      </div>
    </div>
  );
}
