import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { api, streamNDJSON, type WatchEvent } from './api';

/**
 * Fetch a JSON endpoint with react-query. Pass path=null to skip the request.
 * The key must start with the resource name (for example ['nodes']).
 */
export function useApi<T>(
  key: unknown[],
  path: string | null,
  refetchInterval?: number | false,
): UseQueryResult<T, Error> {
  return useQuery<T, Error>({
    queryKey: key,
    queryFn: ({ signal }) => api<T>(path as string, { signal }),
    enabled: path !== null && path !== '',
    refetchInterval: refetchInterval ?? false,
    retry: (count, err) => {
      const status = (err as { status?: number }).status ?? 0;
      if (status === 401 || status === 403 || status === 404) return false;
      return count < 1;
    },
  });
}

export type StreamStatus = 'connecting' | 'live' | 'reconnecting' | 'offline';

/**
 * Subscribe to the server change stream. Any resource change invalidates
 * active queries (debounced) so every page stays live without per-page
 * polling. Reconnects with backoff and resumes from the last revision.
 */
export function useWatchStream(enabled: boolean): StreamStatus {
  const qc = useQueryClient();
  const [status, setStatus] = useState<StreamStatus>('connecting');
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    if (!enabled) {
      setStatus('offline');
      return;
    }
    let stopped = false;
    let controller: AbortController | null = null;
    let backoff = 1000;
    let revision = 0;
    const schedule = () => {
      if (timer.current) return;
      timer.current = setTimeout(() => {
        timer.current = null;
        if (!stopped) void qc.invalidateQueries();
      }, 350);
    };
    const run = async () => {
      while (!stopped) {
        controller = new AbortController();
        setStatus((s) => (s === 'live' ? 'reconnecting' : s === 'offline' ? 'connecting' : s));
        try {
          const query = revision > 0 ? `?since=${revision}` : '';
          await streamNDJSON(
            `/api/v1/watch${query}`,
            (raw) => {
              const ev = raw as unknown as WatchEvent;
              if (typeof ev.revision === 'number' && ev.revision > revision) revision = ev.revision;
              if (ev.type === 'HEARTBEAT') {
                setStatus('live');
                return;
              }
              if (ev.type === 'RESYNC') {
                void qc.invalidateQueries();
                return;
              }
              setStatus('live');
              schedule();
            },
            controller.signal,
          );
          // Stream ended normally (for example the 1h deadline): reconnect.
          if (!stopped) await new Promise((r) => setTimeout(r, 300));
        } catch (err) {
          if (stopped) return;
          const status = (err as { status?: number }).status;
          if (status === 401) {
            setStatus('offline');
            return;
          }
          setStatus('reconnecting');
          await new Promise((r) => setTimeout(r, backoff));
          backoff = Math.min(backoff * 2, 15000);
        }
      }
    };
    void run();
    return () => {
      stopped = true;
      if (timer.current) {
        clearTimeout(timer.current);
        timer.current = null;
      }
      controller?.abort();
    };
  }, [enabled, qc]);

  return status;
}

/** Persist a small piece of UI state in localStorage. */
export function useLocalState<T extends string>(key: string, initial: T): [T, (v: T) => void] {
  const [value, setValue] = useState<T>(() => {
    try {
      return (localStorage.getItem(key) as T | null) ?? initial;
    } catch {
      return initial;
    }
  });
  const set = (v: T) => {
    setValue(v);
    try {
      localStorage.setItem(key, v);
    } catch {
      /* ignore */
    }
  };
  return [value, set];
}
