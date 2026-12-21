import type { ReactNode } from 'react';
import { Badge, PhaseBadge } from './ui';
import { fmtPct } from '../format';

export interface EvidenceItem {
  source: string;
  metric?: string;
  value?: string;
  detail?: string;
}

export interface RiskFactor {
  name: string;
  detail: string;
  weight: number;
  score: number;
  contribution: number;
}

export interface RiskReport {
  workload: string;
  namespace: string;
  score: number;
  level: string;
  factors?: RiskFactor[];
  observed: string;
  decision: string;
  rationale: string;
  evidence?: EvidenceItem[];
  confidence: number;
  uncertainty: string;
  expectedOutcome: string;
  proposed?: boolean;
}

export interface HypothesisItem {
  cause: string;
  detail: string;
  confidence: number;
  evidence?: EvidenceItem[];
}

export function EvidenceList({ evidence }: { evidence?: EvidenceItem[] }) {
  if (!evidence || evidence.length === 0) return null;
  return (
    <ul className="mt-2 flex flex-col gap-1.5">
      {evidence.map((e, i) => (
        <li key={i} className="rounded-md border border-ink-700/60 bg-ink-950/60 px-2.5 py-1.5 text-xs">
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge tone="slate">{e.source}</Badge>
            {e.metric && <span className="mono text-cyan-300/90">{e.metric}</span>}
            {e.value && <span className="mono ml-auto text-slate-300">{e.value}</span>}
          </div>
          {e.detail && <div className="mt-1 text-slate-400">{e.detail}</div>}
        </li>
      ))}
    </ul>
  );
}

export function DecisionBlock({
  observed,
  decision,
  rationale,
  confidence,
  uncertainty,
  expectedOutcome,
  evidence,
}: {
  observed?: string;
  decision?: string;
  rationale?: string;
  confidence?: number;
  uncertainty?: string;
  expectedOutcome?: string;
  evidence?: EvidenceItem[];
}) {
  return (
    <div className="flex flex-col gap-2 text-sm">
      {observed && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Observed</div>
          <p className="text-slate-200">{observed}</p>
        </div>
      )}
      {decision && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Decision</div>
          <p className="text-slate-200">{decision}</p>
        </div>
      )}
      {rationale && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Rationale</div>
          <p className="text-slate-300">{rationale}</p>
        </div>
      )}
      {confidence !== undefined && (
        <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
          <span>Confidence</span>
          <Badge tone={confidence >= 0.8 ? 'green' : confidence >= 0.5 ? 'amber' : 'slate'}>{fmtPct(confidence * 100, 0)}</Badge>
        </div>
      )}
      {uncertainty && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Uncertainty</div>
          <p className="text-xs text-slate-400">{uncertainty}</p>
        </div>
      )}
      {expectedOutcome && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Expected outcome</div>
          <p className="text-xs text-slate-400">{expectedOutcome}</p>
        </div>
      )}
      {evidence && evidence.length > 0 && (
        <div>
          <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">Evidence</div>
          <EvidenceList evidence={evidence} />
        </div>
      )}
    </div>
  );
}

export function RiskReportView({ report }: { report: RiskReport }) {
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div className="text-3xl font-semibold tabular-nums text-slate-100">{report.score.toFixed(1)}</div>
        <div>
          <div className="flex items-center gap-2">
            <PhaseBadge value={report.level} />
            <span className="text-sm font-medium text-slate-200">{report.workload}</span>
            {report.proposed && <Badge tone="violet">proposed</Badge>}
          </div>
          <div className="text-xs text-slate-500">risk score out of 100 (higher is riskier)</div>
        </div>
      </div>
      {report.factors && report.factors.length > 0 && (
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>Factor</th>
                <th>Detail</th>
                <th className="text-right">Weight</th>
                <th className="text-right">Score</th>
                <th className="text-right">Contribution</th>
              </tr>
            </thead>
            <tbody>
              {report.factors.map((f) => (
                <tr key={f.name}>
                  <td className="mono text-cyan-300/90">{f.name}</td>
                  <td className="text-xs text-slate-400">{f.detail}</td>
                  <td className="text-right tabular-nums">{f.weight}</td>
                  <td className="text-right tabular-nums">{f.score.toFixed(1)}</td>
                  <td className="text-right tabular-nums text-amber-300">+{f.contribution.toFixed(1)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <DecisionBlock
        observed={report.observed}
        decision={report.decision}
        rationale={report.rationale}
        confidence={report.confidence}
        uncertainty={report.uncertainty}
        expectedOutcome={report.expectedOutcome}
        evidence={report.evidence}
      />
    </div>
  );
}

export function HypothesisList({ hypotheses, emptyLabel }: { hypotheses?: HypothesisItem[]; emptyLabel?: ReactNode }) {
  if (!hypotheses || hypotheses.length === 0) {
    return <div className="text-sm text-slate-500">{emptyLabel ?? 'No failure hypotheses. The resource has not failed.'}</div>;
  }
  return (
    <ol className="flex flex-col gap-3">
      {hypotheses.map((h, i) => (
        <li key={`${h.cause}-${i}`} className="rounded-lg border border-ink-700/60 bg-ink-950/50 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold text-slate-500">#{i + 1}</span>
            <span className="mono text-sm text-amber-200">{h.cause}</span>
            <Badge tone={h.confidence >= 0.7 ? 'amber' : 'slate'}>{fmtPct((h.confidence ?? 0) * 100, 0)} confidence</Badge>
          </div>
          <p className="mt-1 text-sm text-slate-300">{h.detail}</p>
          <EvidenceList evidence={h.evidence} />
        </li>
      ))}
    </ol>
  );
}
