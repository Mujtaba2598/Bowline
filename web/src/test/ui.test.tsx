import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Badge, PhaseBadge, ProgressBar, toneForValue } from '../components/ui';
import { HypothesisList, RiskReportView, type RiskReport } from '../components/Decision';

describe('status presentation', () => {
  it('maps phases to tones', () => {
    expect(toneForValue('Running')).toBe('green');
    expect(toneForValue('Failed')).toBe('red');
    expect(toneForValue('Pending')).toBe('amber');
    expect(toneForValue('Lost')).toBe('red');
    expect(toneForValue('Ready')).toBe('green');
    expect(toneForValue('NotReady')).toBe('red');
    expect(toneForValue('dismissed')).toBe('slate');
  });

  it('renders phase and plain badges', () => {
    render(
      <div>
        <PhaseBadge value="Running" />
        <PhaseBadge value="Failed" />
        <Badge tone="violet">automatic</Badge>
      </div>,
    );
    expect(screen.getByText('Running')).toBeInTheDocument();
    expect(screen.getByText('Failed')).toBeInTheDocument();
    expect(screen.getByText('automatic')).toBeInTheDocument();
  });

  it('renders a progress bar with a clamped width', () => {
    const { container } = render(<ProgressBar value={50} max={100} label="CPU" />);
    const inner = container.querySelector('.bg-cyan-400') as HTMLElement | null;
    expect(inner).not.toBeNull();
    expect(inner?.style.width).toBe('50%');
    expect(screen.getByText('CPU')).toBeInTheDocument();
  });
});

describe('decision transparency components', () => {
  it('renders a risk report with factors and evidence', () => {
    const report: RiskReport = {
      workload: 'ticker',
      namespace: 'default',
      score: 37,
      level: 'medium',
      factors: [{ name: 'replica-colocation', detail: '3 of 3 replicas on one node', weight: 0.25, score: 100, contribution: 25 }],
      observed: '3 replicas on node-1',
      decision: 'deployment risk is medium (score 37.0/100)',
      rationale: 'single node placement',
      evidence: [{ source: 'risk-analysis', metric: 'replica-colocation', value: '100/100', detail: '3 of 3 running replicas are on node node-1' }],
      confidence: 0.9,
      uncertainty: 'heuristic estimate',
      expectedOutcome: 'review placement',
    };
    render(<RiskReportView report={report} />);
    expect(screen.getByText('37.0')).toBeInTheDocument();
    expect(screen.getAllByText('replica-colocation').length).toBeGreaterThan(0);
    expect(screen.getByText('deployment risk is medium (score 37.0/100)')).toBeInTheDocument();
    expect(screen.getByText('heuristic estimate')).toBeInTheDocument();
    expect(screen.getByText('90%')).toBeInTheDocument();
  });

  it('renders hypotheses with their confidence', () => {
    render(<HypothesisList hypotheses={[{ cause: 'ExitNonZero', detail: 'process exited with code 1', confidence: 0.8 }]} />);
    expect(screen.getByText('ExitNonZero')).toBeInTheDocument();
    expect(screen.getByText('80% confidence')).toBeInTheDocument();
  });

  it('explains when there are no hypotheses', () => {
    render(<HypothesisList hypotheses={[]} />);
    expect(screen.getByText(/No failure hypotheses/i)).toBeInTheDocument();
  });
});
