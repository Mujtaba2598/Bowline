// Small dependency-free SVG charts used across the dashboard.

export interface ChartPoint {
  timestamp: string | number;
  value: number;
}

function toPoints(points: ChartPoint[]): { t: number; v: number }[] {
  return points
    .map((p) => ({ t: typeof p.timestamp === 'number' ? p.timestamp : new Date(p.timestamp).getTime(), v: p.value }))
    .filter((p) => Number.isFinite(p.t) && Number.isFinite(p.v));
}

export function Sparkline({ values, height = 40, color = '#22d3ee' }: { values: number[]; height?: number; color?: string }) {
  const w = 160;
  const h = height;
  const clean = values.filter((v) => Number.isFinite(v));
  if (clean.length < 2) {
    return <div className="flex items-center justify-center text-[11px] text-slate-600" style={{ height }}>collecting samples…</div>;
  }
  const min = Math.min(...clean);
  const max = Math.max(...clean);
  const span = max - min || 1;
  const step = w / (clean.length - 1);
  const pts = clean.map((v, i) => `${(i * step).toFixed(1)},${(h - 3 - ((v - min) / span) * (h - 6)).toFixed(1)}`);
  const area = `0,${h} ${pts.join(' ')} ${w},${h}`;
  return (
    <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className="w-full" style={{ height }} role="img" aria-label="trend">
      <polygon points={area} fill={color} opacity={0.1} />
      <polyline points={pts.join(' ')} fill="none" stroke={color} strokeWidth={1.8} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

export function AreaChart({
  points,
  height = 170,
  color = '#22d3ee',
  unit = '%',
  emptyLabel = 'No samples in this window yet. Samples are collected every few seconds while the agent reports.',
}: {
  points: ChartPoint[];
  height?: number;
  color?: string;
  unit?: string;
  emptyLabel?: string;
}) {
  const data = toPoints(points);
  if (data.length < 2) {
    return (
      <div className="flex items-center justify-center rounded-lg border border-dashed border-ink-700/70 px-4 text-center text-xs text-slate-500" style={{ height }}>
        {emptyLabel}
      </div>
    );
  }
  const w = 720;
  const h = height;
  const padL = 40;
  const padR = 10;
  const padT = 10;
  const padB = 22;
  const iw = w - padL - padR;
  const ih = h - padT - padB;
  const minRaw = Math.min(...data.map((d) => d.v));
  const maxRaw = Math.max(...data.map((d) => d.v));
  const min = Math.min(0, minRaw);
  const max = maxRaw === min ? maxRaw + 1 : maxRaw * 1.08;
  const x = (t: number) => padL + ((t - data[0].t) / Math.max(1, data[data.length - 1].t - data[0].t)) * iw;
  const y = (v: number) => padT + ih - ((v - min) / (max - min || 1)) * ih;
  const line = data.map((d) => `${x(d.t).toFixed(1)},${y(d.v).toFixed(1)}`).join(' ');
  const area = `${padL},${padT + ih} ${line} ${(padL + iw).toFixed(1)},${padT + ih}`;
  const ticks = [min, (min + max) / 2, max];
  const fmt = (v: number) => `${v >= 100 ? v.toFixed(0) : v.toFixed(1)}${unit}`;
  const last = data[data.length - 1];
  const fmtClock = (t: number) => new Date(t).toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit' });
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="w-full" style={{ height }} preserveAspectRatio="none" role="img" aria-label="metric history">
      {ticks.map((tv, i) => (
        <g key={i}>
          <line x1={padL} x2={w - padR} y1={y(tv)} y2={y(tv)} stroke="#1e3354" strokeWidth={1} strokeDasharray={i === 0 ? undefined : '3 4'} vectorEffect="non-scaling-stroke" />
          <text x={padL - 6} y={y(tv) + 3} textAnchor="end" fontSize={10} fill="#64748b">
            {fmt(tv)}
          </text>
        </g>
      ))}
      <polygon points={area} fill={color} opacity={0.12} />
      <polyline points={line} fill="none" stroke={color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
      <circle cx={x(last.t)} cy={y(last.v)} r={3} fill={color} />
      <text x={padL} y={h - 6} fontSize={10} fill="#64748b">
        {fmtClock(data[0].t)}
      </text>
      <text x={w - padR} y={h - 6} textAnchor="end" fontSize={10} fill="#64748b">
        {fmtClock(last.t)}
      </text>
    </svg>
  );
}

export function UsageBar({ percent, tone = 'cyan' }: { percent: number; tone?: 'cyan' | 'amber' | 'red' | 'green' }) {
  const p = Math.max(0, Math.min(100, percent));
  const color = tone === 'red' ? 'bg-rose-400' : tone === 'amber' ? 'bg-amber-400' : tone === 'green' ? 'bg-emerald-400' : 'bg-cyan-400';
  return (
    <div className="h-1.5 w-full min-w-[60px] overflow-hidden rounded-full bg-ink-800">
      <div className={`h-full rounded-full ${color}`} style={{ width: `${p}%` }} />
    </div>
  );
}
