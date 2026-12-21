import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { api, clearToken, getToken, saveToken, type MeResponse } from './api';

export interface SessionUser {
  name: string;
  displayName: string;
  roles: string[];
  permissions: Record<string, string[]>;
}

interface AuthContextValue {
  user: SessionUser | null;
  ready: boolean;
  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  can: (resource: string, verb: string) => boolean;
}

const AuthContext = createContext<AuthContextValue | null>(null);

interface LoginResponse {
  token: string;
  expiresAt: string;
  user: { name: string; displayName: string; roles: string[] };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<SessionUser | null>(null);
  const [ready, setReady] = useState(false);

  const loadMe = useCallback(async () => {
    const me = await api<MeResponse>('/api/v1/auth/me');
    setUser({
      name: me.user.name,
      displayName: me.user.displayName || me.user.name,
      roles: me.user.roles ?? [],
      permissions: me.permissions ?? {},
    });
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      if (!getToken()) {
        setReady(true);
        return;
      }
      try {
        const me = await api<MeResponse>('/api/v1/auth/me');
        if (cancelled) return;
        setUser({
          name: me.user.name,
          displayName: me.user.displayName || me.user.name,
          roles: me.user.roles ?? [],
          permissions: me.permissions ?? {},
        });
      } catch {
        clearToken();
      } finally {
        if (!cancelled) setReady(true);
      }
    })();
    const onUnauthorized = () => {
      clearToken();
      setUser(null);
    };
    window.addEventListener('bowline:unauthorized', onUnauthorized);
    return () => {
      cancelled = true;
      window.removeEventListener('bowline:unauthorized', onUnauthorized);
    };
  }, []);

  const login = useCallback(
    async (username: string, password: string) => {
      const res = await api<LoginResponse>('/api/v1/auth/login', {
        method: 'POST',
        body: { username, password },
        auth: false,
      });
      saveToken(res.token);
      await loadMe();
    },
    [loadMe],
  );

  const logout = useCallback(async () => {
    try {
      await api('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      /* the token is stateless; clearing it is enough */
    }
    clearToken();
    setUser(null);
  }, []);

  const can = useCallback(
    (resource: string, verb: string) => {
      if (!user) return false;
      const perms = user.permissions ?? {};
      const verbs = perms[resource] ?? perms['*'] ?? [];
      return verbs.includes('*') || verbs.includes(verb);
    },
    [user],
  );

  const value = useMemo<AuthContextValue>(() => ({ user, ready, login, logout, can }), [user, ready, login, logout, can]);
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider');
  return ctx;
}
