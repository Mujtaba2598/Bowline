import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { errorMessage } from '../format';

export type Tone = 'slate' | 'green' | 'amber' | 'red' | 'cyan' | 'violet';

export function toneForValue(value?: string | boolean | null): Tone {
  if (value === true) return 'green';
  if (value === false) return 'red';
  switch ((value ?? '').toLowerCase()) {
    case 'running':
    case 'ready':
    case 'succeeded':
    case 'approved':
    case 'executed':
    case 'ok':
    case 'active':
    case 'healthy':
    case 'completed':
    case 'automatic':
    case 'enforce':
    case 'true':
    case 'available':
    case 'low':
      return 'green';
    case 'pending':
    case 'scheduled':
    case 'starting':
    case 'degraded':
    case 'warning':
    case 'warn':
    case 'pending-approval':
    case 'observe':
    case 'medium':
    case 'elevated':
    case 'info':
      return value === 'info' ? 'cyan' : 'amber';
    case 'failed':
    case 'lost':
    case 'notready':
    case 'rejected':
    case 'critical':
    case 'unhealthy':
    case 'error':
    case 'high':
    case 'false':
      return 'red';
    case 'dismissed':
    case 'expired':
    case 'unknown':
      return 'slate';
    default:
      return value ? 'cyan' : 'slate';
  }
}

export function Badge({ tone = 'slate', children, title }: { tone?: Tone; children: ReactNode; title?: string }) {
  return (
    <span className={`badge badge-${tone}`} title={title}>
      {children}
    </span>
  );
}

export function PhaseBadge({ value }: { value?: string | boolean | null }) {
  const text = value === undefined || value === null || value === '' ? 'unknown' : String(value);
  return <Badge tone={toneForValue(value)}>{text}</Badge>;
}

export function Spinner({ label }: { label?: string }) {
  return (
    <div className="flex items-center gap-2 py-6 text-sm text-slate-400">
      <span className="inline-block h-4 w-4 animate-spin rounded-full border-2 border-cyan-400/30 border-t-cyan-400" />
      {label ?? 'Loading…'}
    </div>
  );
}

export function ErrorBox({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return (
    <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-sm text-rose-200">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span>
          <span className="font-semibold">Request failed: </span>
          {errorMessage(error)}
        </span>
        {onRetry && (
          <button className="btn btn-sm" onClick={onRetry} type="button">
            Retry
          </button>
        )}
      </div>
    </div>
  );
}

export function Empty({ title, hint, action }: { title: string; hint?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-ink-700/70 px-4 py-10 text-center">
      <div className="text-sm font-medium text-slate-300">{title}</div>
      {hint && <div className="max-w-xl text-xs text-slate-500">{hint}</div>}
      {action}
    </div>
  );
}

export function Card({
  title,
  subtitle,
  actions,
  children,
  className = '',
  bodyClass = 'card-body',
}: {
  title?: ReactNode;
  subtitle?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClass?: string;
}) {
  return (
    <section className={`card ${className}`}>
      {(title || actions) && (
        <div className="card-header">
          <div>
            {title && <h2 className="text-sm font-semibold tracking-wide text-slate-100">{title}</h2>}
            {subtitle && <p className="mt-0.5 text-xs text-slate-500">{subtitle}</p>}
          </div>
          {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
        </div>
      )}
      <div className={bodyClass}>{children}</div>
    </section>
  );
}

export function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-white">{title}</h1>
        {subtitle && <p className="mt-1 max-w-3xl text-sm text-slate-400">{subtitle}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function Stat({ label, value, hint, tone = 'slate', icon }: { label: string; value: ReactNode; hint?: ReactNode; tone?: Tone; icon?: ReactNode }) {
  const accent: Record<Tone, string> = {
    slate: 'text-slate-100',
    green: 'text-emerald-300',
    amber: 'text-amber-300',
    red: 'text-rose-300',
    cyan: 'text-cyan-300',
    violet: 'text-violet-300',
  };
  return (
    <div className="card card-body flex flex-col gap-1">
      <div className="flex items-center justify-between text-[11px] font-semibold uppercase tracking-wider text-slate-500">
        <span>{label}</span>
        {icon}
      </div>
      <div className={`text-2xl font-semibold tabular-nums ${accent[tone]}`}>{value}</div>
      {hint && <div className="text-xs text-slate-500">{hint}</div>}
    </div>
  );
}

export function Field({ label, hint, children, className = '' }: { label: string; hint?: string; children: ReactNode; className?: string }) {
  return (
    <label className={`block ${className}`}>
      <span className="label">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-[11px] text-slate-500">{hint}</span>}
    </label>
  );
}

export function Modal({ open, title, onClose, children, wide }: { open: boolean; title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/60 p-4 backdrop-blur-sm" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`card my-8 w-full ${wide ? 'max-w-3xl' : 'max-w-lg'} bg-ink-900 shadow-2xl`}>
        <div className="card-header">
          <h2 className="text-sm font-semibold text-white">{title}</h2>
          <button type="button" className="btn btn-sm" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </div>
        <div className="card-body">{children}</div>
      </div>
    </div>
  );
}

export function Tabs({ tabs, active, onChange }: { tabs: { id: string; label: string; badge?: ReactNode }[]; active: string; onChange: (id: string) => void }) {
  return (
    <div className="mb-4 flex flex-wrap gap-1 border-b border-ink-700/60">
      {tabs.map((t) => (
        <button key={t.id} type="button" className={`tab ${active === t.id ? 'tab-active' : ''}`} onClick={() => onChange(t.id)}>
          {t.label}
          {t.badge !== undefined && <span className="ml-1.5 rounded bg-ink-800 px-1.5 py-0.5 text-[10px] text-slate-400">{t.badge}</span>}
        </button>
      ))}
    </div>
  );
}

export function ProgressBar({ value, max = 100, tone = 'cyan', label, className = '' }: { value: number; max?: number; tone?: Tone; label?: string; className?: string }) {
  const pct = max > 0 ? Math.max(0, Math.min(100, (value / max) * 100)) : 0;
  const colors: Record<Tone, string> = {
    slate: 'bg-slate-400',
    green: 'bg-emerald-400',
    amber: 'bg-amber-400',
    red: 'bg-rose-400',
    cyan: 'bg-cyan-400',
    violet: 'bg-violet-400',
  };
  return (
    <div className={className}>
      {label && <div className="mb-1 flex justify-between text-[11px] text-slate-400"><span>{label}</span><span className="tabular-nums">{value.toFixed(1)}%</span></div>}
      <div className="h-1.5 w-full overflow-hidden rounded-full bg-ink-800">
        <div className={`h-full rounded-full ${colors[tone]} transition-all`} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

export function usageTone(pct: number): Tone {
  if (pct >= 90) return 'red';
  if (pct >= 75) return 'amber';
  return 'cyan';
}

export function JsonBlock({ value, maxHeight = 'none' }: { value: unknown; maxHeight?: string }) {
  return (
    <pre className="mono overflow-auto rounded-lg border border-ink-700/60 bg-ink-950/80 p-3 text-slate-300" style={{ maxHeight }}>
      {JSON.stringify(value, null, 2)}
    </pre>
  );
}

export function KV({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5 py-1.5 sm:flex-row sm:gap-3">
      <dt className="w-44 shrink-0 text-xs uppercase tracking-wider text-slate-500">{label}</dt>
      <dd className="min-w-0 break-words text-sm text-slate-200">{children}</dd>
    </div>
  );
}

export function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="btn btn-sm"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        } catch {
          setCopied(false);
        }
      }}
    >
      {copied ? 'Copied' : label}
    </button>
  );
}

// --- Toasts ---

interface ToastItem {
  id: number;
  kind: 'ok' | 'err' | 'info';
  message: string;
}

interface ToastApi {
  ok: (message: string) => void;
  err: (error: unknown) => void;
  info: (message: string) => void;
}

const ToastContext = createContext<ToastApi | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const nextId = useRef(1);
  const push = useCallback((kind: ToastItem['kind'], message: string) => {
    const id = nextId.current++;
    setItems((cur) => [...cur.slice(-4), { id, kind, message }]);
    setTimeout(() => setItems((cur) => cur.filter((t) => t.id !== id)), kind === 'err' ? 8000 : 4500);
  }, []);
  const apiValue = useMemo<ToastApi>(
    () => ({
      ok: (m) => push('ok', m),
      err: (e) => push('err', errorMessage(e)),
      info: (m) => push('info', m),
    }),
    [push],
  );
  return (
    <ToastContext.Provider value={apiValue}>
      {children}
      <div className="pointer-events-none fixed bottom-4 right-4 z-[60] flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2">
        {items.map((t) => (
          <div
            key={t.id}
            className={`pointer-events-auto rounded-lg border px-3 py-2 text-sm shadow-xl backdrop-blur ${
              t.kind === 'ok'
                ? 'border-emerald-500/40 bg-emerald-950/90 text-emerald-200'
                : t.kind === 'err'
                  ? 'border-rose-500/40 bg-rose-950/90 text-rose-200'
                  : 'border-cyan-500/40 bg-ink-900/95 text-cyan-100'
            }`}
          >
            {t.message}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): ToastApi {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error('useToast must be used inside ToastProvider');
  return ctx;
}
