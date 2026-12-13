// Small fetch wrapper for Friday's Go API. Every endpoint returns JSON with an
// optional `error` field on failure.

/** Unlocks the server's localhost-only endpoints (coding agent, Upstox
 *  account, paper trading, developer integrations). The server still checks
 *  that the request really comes from this machine. */
export const LOCAL = { 'X-Friday-Local': '1' } as const;

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export interface ApiOptions extends Omit<RequestInit, 'body'> {
  body?: unknown;
  local?: boolean;
}

export async function api<T = any>(path: string, opts: ApiOptions = {}): Promise<T> {
  const { body, local, headers, ...rest } = opts;
  const h: Record<string, string> = { ...(local ? LOCAL : {}), ...((headers as Record<string, string>) ?? {}) };
  let payload: BodyInit | undefined;
  if (body instanceof FormData) payload = body;
  else if (body !== undefined) {
    h['Content-Type'] = 'application/json';
    payload = JSON.stringify(body);
  }
  const r = await fetch(path, { ...rest, headers: h, body: payload });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new ApiError(j.error || j.message || `HTTP ${r.status}`, r.status);
  return j as T;
}

/** Stream a POST endpoint that answers with Server-Sent Events (`data: {...}\n\n`). */
export async function streamSSE(
  path: string,
  body: unknown,
  onEvent: (ev: any) => void,
  signal?: AbortSignal,
): Promise<void> {
  const r = await fetch(path, {
    method: 'POST',
    headers: { ...LOCAL, 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    signal,
  });
  if (!r.ok || !r.body) {
    const j = await r.json().catch(() => ({}));
    throw new ApiError(j.error || `HTTP ${r.status}`, r.status);
  }
  const reader = r.body.getReader();
  const dec = new TextDecoder();
  let buf = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let i: number;
    while ((i = buf.indexOf('\n\n')) >= 0) {
      const chunk = buf.slice(0, i);
      buf = buf.slice(i + 2);
      if (chunk.startsWith('data: ')) {
        try {
          onEvent(JSON.parse(chunk.slice(6)));
        } catch (e) {
          console.warn('bad SSE chunk', e);
        }
      }
    }
  }
}

export function store<T>(key: string): T | null;
export function store<T>(key: string, value: T): void;
export function store<T>(key: string, value?: T): T | null | void {
  try {
    if (value === undefined) return JSON.parse(localStorage.getItem(key) ?? 'null') as T | null;
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    return null;
  }
}
