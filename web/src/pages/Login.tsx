import { useState, type FormEvent } from 'react';
import { useAuth } from '../auth';
import { errorMessage } from '../format';

export default function LoginPage() {
  const { login } = useAuth();
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setBusy(true);
    try {
      await login(username.trim(), password);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center px-4">
      <div className="w-full max-w-md">
        <div className="mb-6 flex flex-col items-center gap-2 text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl border border-cyan-500/40 bg-cyan-500/10">
            <svg width="34" height="34" viewBox="0 0 32 32" fill="none" aria-hidden>
              <path d="M6 10c4.5 5.5 15.5 5.5 20 0M6 22c4.5-5.5 15.5-5.5 20 0" stroke="#22d3ee" strokeWidth="2.4" strokeLinecap="round" />
              <circle cx="16" cy="16" r="2.4" fill="#22d3ee" />
            </svg>
          </div>
          <h1 className="text-2xl font-semibold tracking-[0.22em] text-white">BOWLINE</h1>
          <p className="text-sm text-slate-400">Sign in to the infrastructure control plane</p>
        </div>
        <form onSubmit={submit} className="card card-body flex flex-col gap-4">
          <label className="block">
            <span className="label">Username</span>
            <input className="input" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" autoFocus required />
          </label>
          <label className="block">
            <span className="label">Password</span>
            <input className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
          </label>
          {error && <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">{error}</div>}
          <button type="submit" className="btn btn-primary w-full py-2" disabled={busy}>
            {busy ? 'Signing in…' : 'Sign in'}
          </button>
          <p className="text-center text-[11px] leading-relaxed text-slate-500">
            First start: the generated admin password is written to <code className="mono text-slate-400">&lt;data-dir&gt;/admin-password</code> on the server, unless{' '}
            <code className="mono text-slate-400">--admin-password</code> or <code className="mono text-slate-400">BOWLINE_ADMIN_PASSWORD</code> was set.
          </p>
        </form>
      </div>
    </div>
  );
}
