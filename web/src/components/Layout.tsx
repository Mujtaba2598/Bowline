import { useState, type ReactNode } from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import { useAuth } from '../auth';
import { useWatchStream } from '../hooks';
import { useApi } from '../hooks';
import type { Approval } from '../api';

interface NavItem {
  to: string;
  label: string;
  icon: string;
  end?: boolean;
}

interface NavGroup {
  title: string;
  items: NavItem[];
}

const GROUPS: NavGroup[] = [
  { title: 'Overview', items: [{ to: '/', label: 'Dashboard', icon: 'dashboard', end: true }] },
  {
    title: 'Infrastructure',
    items: [
      { to: '/clusters', label: 'Clusters', icon: 'cluster' },
      { to: '/nodes', label: 'Nodes', icon: 'node' },
      { to: '/workloads', label: 'Workloads', icon: 'workload' },
      { to: '/allocations', label: 'Allocations', icon: 'layers' },
      { to: '/scheduling', label: 'Scheduling', icon: 'cpu' },
    ],
  },
  {
    title: 'Intelligence',
    items: [
      { to: '/intelligence', label: 'Intelligence', icon: 'spark' },
      { to: '/recommendations', label: 'Recommendations', icon: 'bulb' },
    ],
  },
  {
    title: 'Operations',
    items: [
      { to: '/automation', label: 'Automation', icon: 'bot' },
      { to: '/events', label: 'Events', icon: 'list' },
      { to: '/logs', label: 'Logs', icon: 'terminal' },
    ],
  },
  {
    title: 'Governance',
    items: [
      { to: '/access', label: 'Access & audit', icon: 'shield' },
      { to: '/secrets', label: 'Secrets', icon: 'key' },
    ],
  },
  {
    title: 'Platform',
    items: [
      { to: '/runtime', label: 'Runtime', icon: 'hex' },
      { to: '/system', label: 'System', icon: 'wrench' },
    ],
  },
];

function Icon({ name }: { name: string }) {
  const common = {
    width: 16,
    height: 16,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: 1.8,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
    'aria-hidden': true,
  };
  switch (name) {
    case 'dashboard':
      return (
        <svg {...common}>
          <rect x="3" y="3" width="7" height="9" rx="1.5" />
          <rect x="14" y="3" width="7" height="5" rx="1.5" />
          <rect x="14" y="12" width="7" height="9" rx="1.5" />
          <rect x="3" y="16" width="7" height="5" rx="1.5" />
        </svg>
      );
    case 'cluster':
      return (
        <svg {...common}>
          <circle cx="12" cy="12" r="3" />
          <circle cx="5" cy="5" r="2" />
          <circle cx="19" cy="5" r="2" />
          <circle cx="5" cy="19" r="2" />
          <circle cx="19" cy="19" r="2" />
          <path d="M6.5 6.5 9.8 9.8M17.5 6.5l-3.3 3.3M6.5 17.5l3.3-3.3M17.5 17.5l-3.3-3.3" />
        </svg>
      );
    case 'node':
      return (
        <svg {...common}>
          <rect x="3" y="4" width="18" height="7" rx="2" />
          <rect x="3" y="13" width="18" height="7" rx="2" />
          <path d="M7 7.5h.01M7 16.5h.01M11 7.5h6M11 16.5h6" />
        </svg>
      );
    case 'workload':
      return (
        <svg {...common}>
          <path d="M12 3 3 7.5v9L12 21l9-4.5v-9L12 3Z" />
          <path d="M3 7.5 12 12l9-4.5M12 12v9" />
        </svg>
      );
    case 'layers':
      return (
        <svg {...common}>
          <path d="m12 3 9 5-9 5-9-5 9-5Z" />
          <path d="m3 13 9 5 9-5M3 17l9 5 9-5" />
        </svg>
      );
    case 'cpu':
      return (
        <svg {...common}>
          <rect x="6" y="6" width="12" height="12" rx="2" />
          <path d="M9 9h6v6H9zM9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4" />
        </svg>
      );
    case 'spark':
      return (
        <svg {...common}>
          <path d="M12 3v4M12 17v4M3 12h4M17 12h4M5.6 5.6l2.8 2.8M15.6 15.6l2.8 2.8M5.6 18.4l2.8-2.8M15.6 8.4l2.8-2.8" />
          <circle cx="12" cy="12" r="3" />
        </svg>
      );
    case 'bulb':
      return (
        <svg {...common}>
          <path d="M9 18h6M10 21h4M12 3a6 6 0 0 0-3.6 10.8c.7.6 1.1 1.3 1.3 2.2h4.6c.2-.9.6-1.6 1.3-2.2A6 6 0 0 0 12 3Z" />
        </svg>
      );
    case 'bot':
      return (
        <svg {...common}>
          <rect x="4" y="8" width="16" height="11" rx="3" />
          <path d="M12 8V4M9 4h6M9 13h.01M15 13h.01M9 16h6" />
        </svg>
      );
    case 'list':
      return (
        <svg {...common}>
          <path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" />
        </svg>
      );
    case 'terminal':
      return (
        <svg {...common}>
          <rect x="3" y="4" width="18" height="16" rx="2" />
          <path d="m7 9 3 3-3 3M12 15h5" />
        </svg>
      );
    case 'shield':
      return (
        <svg {...common}>
          <path d="M12 3 4.5 6v6c0 4.5 3.2 7.8 7.5 9 4.3-1.2 7.5-4.5 7.5-9V6L12 3Z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
      );
    case 'key':
      return (
        <svg {...common}>
          <circle cx="8" cy="15" r="4" />
          <path d="m10.8 12.2 8.2-8.2M16 7l3 3M13 10l2 2" />
        </svg>
      );
    case 'hex':
      return (
        <svg {...common}>
          <path d="M12 2.5 20 7v10l-8 4.5L4 17V7l8-4.5Z" />
          <path d="M12 8v8M8.5 10l7 4M15.5 10l-7 4" />
        </svg>
      );
    case 'wrench':
      return (
        <svg {...common}>
          <path d="M14.5 6.5a4 4 0 0 0-5.3 5.3L4 17l3 3 5.2-5.2a4 4 0 0 0 5.3-5.3l-2.5 2.5-2.5-2.5 2-3Z" />
        </svg>
      );
    default:
      return null;
  }
}

function StatusPill({ status }: { status: string }) {
  const map: Record<string, { label: string; cls: string }> = {
    live: { label: 'Live', cls: 'border-emerald-500/40 bg-emerald-500/10 text-emerald-300' },
    connecting: { label: 'Connecting', cls: 'border-amber-500/40 bg-amber-500/10 text-amber-300' },
    reconnecting: { label: 'Reconnecting', cls: 'border-amber-500/40 bg-amber-500/10 text-amber-300' },
    offline: { label: 'Offline', cls: 'border-slate-600/60 bg-slate-500/10 text-slate-400' },
  };
  const cfg = map[status] ?? map.offline;
  return (
    <span className={`badge ${cfg.cls}`} title="Server change stream status">
      <span className={`h-1.5 w-1.5 rounded-full ${status === 'live' ? 'bg-emerald-400' : status === 'offline' ? 'bg-slate-500' : 'animate-pulseSoft bg-amber-400'}`} />
      {cfg.label}
    </span>
  );
}

export function Layout({ children }: { children: ReactNode }) {
  const { user, logout } = useAuth();
  const [open, setOpen] = useState(false);
  const location = useLocation();
  const watchStatus = useWatchStream(true);
  const approvals = useApi<{ items: Approval[] }>(['approvals', 'pending', 'nav'], '/api/v1/automation/approvals?state=pending', 15000);
  const pendingCount = approvals.data?.items?.length ?? 0;

  const flat = GROUPS.flatMap((g) => g.items);
  const current =
    flat.find((i) => (i.end ? location.pathname === i.to : location.pathname === i.to || location.pathname.startsWith(i.to + '/')))?.label ?? 'Bowline';

  return (
    <div className="flex min-h-screen">
      {/* Sidebar */}
      <aside
        className={`fixed inset-y-0 left-0 z-40 flex w-64 flex-col border-r border-ink-700/60 bg-ink-950/95 backdrop-blur transition-transform lg:static lg:translate-x-0 ${
          open ? 'translate-x-0' : '-translate-x-full'
        }`}
      >
        <div className="flex items-center gap-3 border-b border-ink-700/60 px-4 py-4">
          <div className="flex h-9 w-9 items-center justify-center rounded-lg border border-cyan-500/40 bg-cyan-500/10">
            <svg width="22" height="22" viewBox="0 0 32 32" fill="none" aria-hidden>
              <path d="M6 10c4.5 5.5 15.5 5.5 20 0M6 22c4.5-5.5 15.5-5.5 20 0" stroke="#22d3ee" strokeWidth="2.4" strokeLinecap="round" />
              <circle cx="16" cy="16" r="2.4" fill="#22d3ee" />
            </svg>
          </div>
          <div>
            <div className="text-sm font-semibold tracking-[0.18em] text-white">BOWLINE</div>
            <div className="text-[10px] uppercase tracking-widest text-slate-500">Infrastructure control</div>
          </div>
        </div>
        <nav className="flex-1 overflow-y-auto px-2 py-3">
          {GROUPS.map((g) => (
            <div key={g.title} className="mb-3">
              <div className="px-3 pb-1 text-[10px] font-semibold uppercase tracking-widest text-slate-600">{g.title}</div>
              {g.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  onClick={() => setOpen(false)}
                  className={({ isActive }) =>
                    `mb-0.5 flex items-center justify-between gap-2 rounded-lg px-3 py-2 text-sm transition ${
                      isActive ? 'bg-cyan-500/10 text-cyan-200 ring-1 ring-cyan-500/30' : 'text-slate-400 hover:bg-ink-800/70 hover:text-slate-200'
                    }`
                  }
                >
                  <span className="flex items-center gap-2.5">
                    <Icon name={item.icon} />
                    {item.label}
                  </span>
                  {item.to === '/automation' && pendingCount > 0 && (
                    <span className="rounded-full bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300" title="Pending approvals">
                      {pendingCount}
                    </span>
                  )}
                </NavLink>
              ))}
            </div>
          ))}
        </nav>
        <div className="border-t border-ink-700/60 px-4 py-3 text-[10px] text-slate-600">Bowline · open source · MIT</div>
      </aside>
      {open && <div className="fixed inset-0 z-30 bg-black/50 lg:hidden" onClick={() => setOpen(false)} />}

      {/* Main */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 flex items-center justify-between gap-3 border-b border-ink-700/60 bg-ink-950/85 px-4 py-2.5 backdrop-blur">
          <div className="flex items-center gap-3">
            <button type="button" className="btn btn-sm lg:hidden" onClick={() => setOpen((v) => !v)} aria-label="Toggle navigation">
              ☰
            </button>
            <span className="text-sm font-medium text-slate-300">{current}</span>
          </div>
          <div className="flex items-center gap-3">
            <StatusPill status={watchStatus} />
            <div className="hidden items-center gap-2 sm:flex">
              <div className="text-right leading-tight">
                <div className="text-xs font-medium text-slate-200">{user?.displayName}</div>
                <div className="text-[10px] text-slate-500">{user?.roles.join(', ')}</div>
              </div>
              <div className="flex h-7 w-7 items-center justify-center rounded-full border border-ink-700 bg-ink-800 text-xs font-semibold uppercase text-cyan-300">
                {user?.name.slice(0, 2)}
              </div>
            </div>
            <button type="button" className="btn btn-sm" onClick={() => void logout()} title="Sign out">
              Sign out
            </button>
          </div>
        </header>
        <main className="mx-auto w-full max-w-[1500px] flex-1 px-4 py-6 sm:px-6">{children}</main>
      </div>
    </div>
  );
}
