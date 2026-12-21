// Formatting helpers shared by dashboard pages.

export function fmtBytes(bytes: number | undefined | null): string {
  if (bytes === undefined || bytes === null || Number.isNaN(bytes)) return '—';
  const abs = Math.abs(bytes);
  if (abs < 1024) return `${bytes} B`;
  const units = ['KiB', 'MiB', 'GiB', 'TiB'];
  let v = bytes / 1024;
  let i = 0;
  while (Math.abs(v) >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

export function fmtCPU(milli: number | undefined | null): string {
  if (milli === undefined || milli === null || Number.isNaN(milli)) return '—';
  if (milli === 0) return '0';
  if (milli < 1000) return `${Math.round(milli)}m`;
  const cores = milli / 1000;
  return `${Number.isInteger(cores) ? cores : cores.toFixed(2)} CPU`;
}

export function fmtPct(v: number | undefined | null, digits = 1): string {
  if (v === undefined || v === null || Number.isNaN(v)) return '—';
  return `${v.toFixed(digits)}%`;
}

export function timeAgo(iso?: string): string {
  if (!iso) return '—';
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return '—';
  const s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (s < 60) return `${s}s ago`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h ${m % 60}m ago`;
  return `${Math.floor(h / 24)}d ago`;
}

export function untilTime(iso?: string): string {
  if (!iso) return '—';
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return '—';
  const s = Math.floor((t - Date.now()) / 1000);
  if (s <= 0) return 'expired';
  if (s < 60) return `${s}s left`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m left`;
  return `${Math.floor(m / 60)}h ${m % 60}m left`;
}

export function fmtTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function fmtDateTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString([], { month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

export function shortId(s?: string): string {
  if (!s) return '—';
  return s.length > 12 ? `${s.slice(0, 12)}…` : s;
}

export function titleCase(s?: string): string {
  if (!s) return '';
  return s.charAt(0).toUpperCase() + s.slice(1);
}

/** Parse CPU quantity such as "250m" or "1" into millicores. */
export function parseCPU(input: string): number {
  const s = input.trim();
  if (!s) return 0;
  if (s.endsWith('m')) return Math.round(Number(s.slice(0, -1)));
  const v = Number(s);
  return Number.isFinite(v) ? Math.round(v * 1000) : NaN;
}

/** Parse memory quantity such as "128Mi" or "1Gi" into bytes. */
export function parseMemory(input: string): number {
  const s = input.trim();
  if (!s) return 0;
  const units: [string, number][] = [
    ['Gi', 1 << 30],
    ['Mi', 1 << 20],
    ['Ki', 1 << 10],
    ['G', 1e9],
    ['M', 1e6],
    ['K', 1e3],
  ];
  for (const [suffix, mult] of units) {
    if (s.endsWith(suffix)) {
      const v = Number(s.slice(0, -suffix.length));
      return Number.isFinite(v) ? Math.round(v * mult) : NaN;
    }
  }
  const v = Number(s);
  return Number.isFinite(v) ? Math.round(v) : NaN;
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  return String(err);
}

export function kvText(map?: Record<string, string>): string {
  if (!map) return '';
  return Object.entries(map)
    .map(([k, v]) => `${k}=${v}`)
    .join(', ');
}

/** Split a command line into words, honouring single/double quotes. */
export function splitCommandLine(input: string): string[] {
  const out: string[] = [];
  let cur = '';
  let inWord = false;
  let quote = '';
  let escaped = false;
  for (const ch of input) {
    if (escaped) {
      cur += ch;
      escaped = false;
      inWord = true;
      continue;
    }
    if (ch === '\\' && quote !== "'") {
      escaped = true;
      inWord = true;
      continue;
    }
    if (quote) {
      if (ch === quote) quote = '';
      else cur += ch;
      inWord = true;
      continue;
    }
    if (ch === "'" || ch === '"') {
      quote = ch;
      inWord = true;
      continue;
    }
    if (/\s/.test(ch)) {
      if (inWord) {
        out.push(cur);
        cur = '';
        inWord = false;
      }
      continue;
    }
    cur += ch;
    inWord = true;
  }
  if (inWord) out.push(cur);
  return out;
}
