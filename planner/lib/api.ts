// The planner's server calls: same origin, JSON, the session cookie.
export class ApiError extends Error {
  constructor(message: string, public status: number, public body: Record<string, unknown>) { super(message); }
}

export async function api<T = Record<string, unknown>>(path: string, body?: unknown, method?: string): Promise<T> {
  const r = await fetch('/api/app/' + path, {
    method: method || (body !== undefined ? 'POST' : 'GET'),
    credentials: 'same-origin',
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : {},
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const out = (await r.json().catch(() => ({}))) as Record<string, unknown>;
  if (!r.ok) throw new ApiError(String(out.error || `Request failed (${r.status})`), r.status, out);
  return out as T;
}

export interface Me { username: string; kdf_salt: string; kdf_iter: number; wrapped_key: string; totp?: boolean }
export interface LoginReply extends Partial<Me> { needs_code?: boolean; challenge?: string }
