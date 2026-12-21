// Typed fetch helpers for the Bowline API. Every request carries the bearer
// token from localStorage. A 401 response triggers a global "unauthorized"
// event so the auth provider can return to the login screen.

const TOKEN_KEY = 'bowline.token';
const USER_KEY = 'bowline.user';

export const API_BASE: string = (import.meta.env.VITE_API_BASE as string | undefined) ?? '';

export class ApiError extends Error {
  status: number;
  code: string;
  details?: unknown;
  constructor(status: number, code: string, message: string, details?: unknown) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

export function getToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_KEY);
  } catch {
    return null;
  }
}

export function saveToken(token: string) {
  try {
    localStorage.setItem(TOKEN_KEY, token);
  } catch {
    /* storage may be disabled; the session still works in memory */
  }
}

export function clearToken() {
  try {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
  } catch {
    /* ignore */
  }
}

export function apiUrl(path: string): string {
  return `${API_BASE}${path}`;
}

export interface RequestOptions {
  method?: string;
  body?: unknown;
  signal?: AbortSignal;
  auth?: boolean;
}

function authHeaders(): Record<string, string> {
  const t = getToken();
  return t ? { Authorization: `Bearer ${t}` } : {};
}

async function parseError(res: Response): Promise<ApiError> {
  let code = '';
  let message = res.statusText || `HTTP ${res.status}`;
  let details: unknown;
  try {
    const data = await res.json();
    if (data && typeof data === 'object' && 'error' in data) {
      const e = (data as { error: { code?: string; message?: string; details?: unknown } }).error;
      code = e.code ?? '';
      message = e.message ?? message;
      details = e.details;
    }
  } catch {
    /* body is not JSON */
  }
  return new ApiError(res.status, code, message, details);
}

export async function api<T = unknown>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { method = 'GET', body, signal, auth = true } = opts;
  const headers: Record<string, string> = { Accept: 'application/json', ...(auth ? authHeaders() : {}) };
  let payload: BodyInit | undefined;
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  let res: Response;
  try {
    res = await fetch(apiUrl(path), { method, headers, body: payload, signal });
  } catch (err) {
    if ((err as Error).name === 'AbortError') throw err;
    throw new ApiError(0, 'NetworkError', `Cannot reach the API server: ${(err as Error).message}`);
  }
  if (res.status === 401 && auth) {
    window.dispatchEvent(new Event('bowline:unauthorized'));
  }
  if (!res.ok) throw await parseError(res);
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  if (!text) return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    return text as unknown as T;
  }
}

/** Build a query string from a record, skipping empty values. */
export function qs(params: Record<string, string | number | boolean | undefined | null>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue;
    u.set(k, String(v));
  }
  const s = u.toString();
  return s ? `?${s}` : '';
}

export interface ListEnvelope<T> {
  items: T[];
}

export async function apiList<T>(path: string, signal?: AbortSignal): Promise<T[]> {
  const res = await api<ListEnvelope<T> | T[]>(path, { signal });
  if (Array.isArray(res)) return res;
  return res?.items ?? [];
}

async function readLines(res: Response, onLine: (line: string) => void, signal?: AbortSignal): Promise<void> {
  if (!res.body) throw new ApiError(500, 'NoStream', 'Streaming is not supported by this browser');
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buf = '';
  try {
    for (;;) {
      if (signal?.aborted) break;
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let idx: number;
      while ((idx = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, idx).trim();
        buf = buf.slice(idx + 1);
        if (line) onLine(line);
      }
    }
  } finally {
    try {
      await reader.cancel();
    } catch {
      /* already closed */
    }
  }
}

/** Follow a newline-delimited JSON stream (logs, watch). */
export async function streamNDJSON(
  path: string,
  onObject: (obj: Record<string, unknown>) => void,
  signal?: AbortSignal,
): Promise<void> {
  const res = await fetch(apiUrl(path), {
    headers: { Accept: 'application/x-ndjson', ...authHeaders() },
    signal,
  });
  if (res.status === 401) window.dispatchEvent(new Event('bowline:unauthorized'));
  if (!res.ok) throw await parseError(res);
  await readLines(
    res,
    (line) => {
      try {
        onObject(JSON.parse(line) as Record<string, unknown>);
      } catch {
        /* ignore malformed line */
      }
    },
    signal,
  );
}

/** Download a binary endpoint with the bearer token and save it as a file. */
export async function downloadFile(path: string, fallbackName: string): Promise<string> {
  const res = await fetch(apiUrl(path), { headers: { ...authHeaders() } });
  if (res.status === 401) window.dispatchEvent(new Event('bowline:unauthorized'));
  if (!res.ok) throw await parseError(res);
  const cd = res.headers.get('Content-Disposition') ?? '';
  const match = /filename="?([^";]+)"?/i.exec(cd);
  const name = match ? match[1] : fallbackName;
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
  return name;
}

// --- Resource types (mirrors api/v1/types.go) ---

export interface ObjectMeta {
  name: string;
  namespace?: string;
  uid?: string;
  resourceVersion?: number;
  generation?: number;
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
  createdAt?: string;
  updatedAt?: string;
}

export interface Condition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  lastTransitionTime?: string;
}

export interface ResourceList {
  cpuMilli: number;
  memoryBytes: number;
  gpu?: number;
}

export interface Workload {
  metadata: ObjectMeta;
  spec: {
    cluster?: string;
    runtime: string;
    image?: string;
    command?: string[];
    args?: string[];
    env?: Record<string, string>;
    replicas: number;
    resources: { requests: ResourceList; limits?: ResourceList };
    restartPolicy?: string;
    nodeSelector?: Record<string, string>;
    schedulingStrategy?: string;
    priority?: number;
    healthCheck?: { type?: string; httpPath?: string; port?: number; intervalSeconds?: number; timeoutSeconds?: number; failureThreshold?: number };
    description?: string;
  };
  status: {
    phase?: string;
    replicas?: number;
    readyReplicas?: number;
    runningReplicas?: number;
    pendingReplicas?: number;
    failedReplicas?: number;
    restartsTotal?: number;
    message?: string;
    conditions?: Condition[];
    observedGeneration?: number;
    lastTransitionAt?: string;
  };
}

export interface Node {
  metadata: ObjectMeta;
  spec: { cluster?: string; labels?: Record<string, string>; unschedulable?: boolean; cordonReason?: string };
  status: {
    phase?: string;
    message?: string;
    heartbeatAt?: string;
    registeredAt?: string;
    capacity: ResourceList;
    allocatable: ResourceList;
    allocated?: ResourceList;
    usage?: { cpuUsedMilli: number; memoryUsedBytes: number; cpuPercent: number; memoryPercent: number };
    runtimes?: { name: string; version?: string; available: boolean; message?: string }[];
    systemInfo?: Record<string, string | number>;
    conditions?: Condition[];
    allocationCount?: number;
    consecutiveFailures?: number;
  };
}

export interface Allocation {
  metadata: ObjectMeta;
  spec: {
    workload: string;
    node?: string;
    replica: number;
    runtime: string;
    image?: string;
    command?: string[];
    args?: string[];
    resources: { requests: ResourceList; limits?: ResourceList };
    restartPolicy: string;
    restartCount?: number;
    scheduledAt?: string;
    cluster?: string;
    priority?: number;
  };
  status: {
    phase: string;
    message?: string;
    pid?: number;
    containerId?: string;
    startedAt?: string;
    finishedAt?: string;
    exitCode?: number;
    health?: string;
    failureReason?: string;
    lastFailure?: { reason: string; message?: string; exitCode?: number; occurredAt: string; node?: string };
    usage?: { cpuUsedMilli: number; memoryUsedBytes: number; processCount?: number };
    restartCount?: number;
    lastReportedAt?: string;
    attempt?: number;
  };
}

export interface EventItem {
  id: number;
  type: string;
  reason: string;
  message: string;
  severity: string;
  source: string;
  actor?: string;
  kind: string;
  namespace?: string;
  name: string;
  timestamp: string;
}

export interface LogLine {
  id?: number;
  allocation: string;
  workload?: string;
  namespace?: string;
  node?: string;
  stream: string;
  message: string;
  timestamp: string;
}

export interface Recommendation {
  metadata: ObjectMeta;
  spec: {
    kind: string;
    severity: string;
    title: string;
    summary: string;
    resourceKind?: string;
    resourceNamespace?: string;
    resourceName?: string;
    observed: string;
    decision: string;
    rationale: string;
    evidence?: { source: string; metric?: string; value?: string; detail?: string }[];
    confidence?: number;
    uncertainty?: string;
    expectedOutcome?: string;
    evidenceSignature?: string;
    validUntil?: string;
  };
  status: {
    state?: string;
    dismissedBy?: string;
    dismissedAt?: string;
    dismissReason?: string;
    firstSeenAt?: string;
    lastRefreshedAt?: string;
  };
}

export interface Approval {
  metadata: ObjectMeta;
  spec: {
    action: string;
    targetKind: string;
    targetNamespace?: string;
    targetName: string;
    requestedBy: string;
    trigger?: string;
    observed: string;
    decision: string;
    rationale: string;
    evidence?: { source: string; metric?: string; value?: string; detail?: string }[];
    confidence?: number;
    uncertainty?: string;
    expectedOutcome?: string;
    parameters?: Record<string, unknown>;
    expiresAt?: string;
  };
  status: {
    state: string;
    decidedBy?: string;
    decidedAt?: string;
    decisionReason?: string;
    executedAt?: string;
    result?: string;
  };
}

export interface AutomationAction {
  metadata: ObjectMeta;
  spec: {
    policy: string;
    action: string;
    mode: string;
    targetKind: string;
    targetNamespace?: string;
    targetName: string;
    trigger?: string;
    observed: string;
    decision: string;
    rationale: string;
    evidence?: { source: string; metric?: string; value?: string; detail?: string }[];
    confidence?: number;
    uncertainty?: string;
    expectedOutcome?: string;
    parameters?: Record<string, unknown>;
  };
  status: { state: string; approval?: string; executedAt?: string; result?: string; error?: string };
}

export interface AutomationPolicy {
  metadata: ObjectMeta;
  spec: {
    enabled: boolean;
    mode: string;
    allowedActions: string[];
    requireApprovalFor?: string[];
    maxActionsPerHour: number;
    maintenanceWindows?: { days?: string[]; startUtc: string; endUtc: string }[];
    excludedNamespaces?: string[];
    failureThreshold?: number;
    nodeFailureThreshold?: number;
    approvalTtlMinutes?: number;
    description?: string;
  };
  status?: Record<string, unknown>;
}

export interface Cluster {
  metadata: ObjectMeta;
  spec: { description?: string; region?: string; labels?: Record<string, string> };
  status: {
    health?: string;
    nodeCount?: number;
    readyNodes?: number;
    workloadCount?: number;
    runningAllocations?: number;
    cpuCapacityMilli?: number;
    cpuScheduledMilli?: number;
    memoryCapacityBytes?: number;
    memoryScheduledBytes?: number;
    updatedAt?: string;
  };
}

export interface UserView {
  metadata: ObjectMeta;
  spec: { displayName?: string; disabled?: boolean };
  status?: { lastLoginAt?: string };
  roles?: string[];
}

export interface Role {
  metadata: ObjectMeta;
  spec: { description?: string; rules: { resources: string[]; verbs: string[] }[] };
}

export interface RoleBinding {
  metadata: ObjectMeta;
  spec: { subjects: { kind: string; name: string }[]; roleRef: { kind: string; name: string } };
}

export interface Secret {
  metadata: ObjectMeta;
  spec: { type?: string; keys?: string[] };
}

export interface AuditRecord {
  id: number;
  time: string;
  actor: string;
  actorType: string;
  verb: string;
  resource: string;
  namespace?: string;
  name?: string;
  result: string;
  statusCode: number;
  ip?: string;
  requestId?: string;
  traceId?: string;
  message?: string;
}

export interface MeResponse {
  user: { name: string; displayName: string; type: string; roles: string[] };
  permissions: Record<string, string[]>;
}

export interface WatchEvent {
  type: 'ADDED' | 'MODIFIED' | 'DELETED' | 'HEARTBEAT' | 'RESYNC' | string;
  revision: number;
  kind?: string;
  namespace?: string;
  name?: string;
  timestamp?: string;
}
