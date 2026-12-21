import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { ToastProvider } from '../components/ui';
import Intelligence from '../pages/Intelligence';

function renderPage() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchInterval: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <ToastProvider>
          <Intelligence />
        </ToastProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const assessmentPayload = {
  assessment: {
    generatedAt: '2026-12-21T08:46:08Z',
    refreshIntervalSeconds: 10,
    lastDurationMs: 12.5,
    lastError: 'boom',
    nodeForecasts: [],
    anomalies: [
      {
        kind: 'x',
        name: 'n',
        metric: 'cpu',
        value: 1,
        median: 0,
        zScore: 4,
        timestamp: '2026-12-21T08:46:08Z',
        detail: 'd',
      },
    ],
    fragmentation: {
      unit: { cpuMilli: 1000, memoryBytes: 1024 },
      readyNodes: 2,
      totalFreeCpuMilli: 500,
      totalFreeMemoryBytes: 512,
      strandedCpuMilli: 100,
      strandedMemoryBytes: 64,
      strandedCpuPercent: 20,
      strandedMemoryPercent: 12.5,
      fragmentedNodes: 1,
      underutilizedNodes: 1,
      idleNodesWithCapacity: 0,
    },
    workloadDemand: [],
    clusterForecast: { samples: 0 },
    recommendationCount: 7,
  },
  recommendations: { open: 1, bySeverity: {}, byKind: {} },
  disclaimer: 'disclaimer',
};

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe('intelligence page', () => {
  it('unwraps the assessment from the API response', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.includes('/api/v1/intelligence/assessment')) {
          return new Response(JSON.stringify(assessmentPayload), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        if (url.includes('/api/v1/workloads')) {
          return new Response(JSON.stringify({ items: [] }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        return new Response('{}', { status: 404 });
      }),
    );

    renderPage();

    await waitFor(() => expect(screen.getByText('Last refresh error: boom')).toBeInTheDocument());
    expect(screen.getByText(/last run/i)).toBeInTheDocument();
    expect(screen.getByText('7')).toBeInTheDocument();
  });
});
