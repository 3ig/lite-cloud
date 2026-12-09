// JSON API client for the signed-in app (cookie session + X-LC-CSRF).
import type { Entry, ErrorBody } from './types';

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public body: ErrorBody | null) { super(message); }
}

let onUnauthorized: () => void = () => {};
// Called on any 401 outside /api/auth/ (the session ended): the app shows the login screen.
export function setUnauthorizedHandler(fn: () => void): void { onUnauthorized = fn; }
export function unauthorized(): void { onUnauthorized(); }

export async function api<T = void>(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = { 'X-LC-CSRF': '1' };
  const opts: RequestInit = { method, headers, credentials: 'same-origin', signal };
  if (body !== undefined) { headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  const r = await fetch(url, opts);
  if (r.status === 204) return undefined as T;
  const ct = r.headers.get('Content-Type') || '';
  const data = ct.includes('json') ? await r.json() : null;
  if (!r.ok) {
    if (r.status === 401 && !url.startsWith('/api/auth/')) onUnauthorized();
    const e = (data as ErrorBody | null)?.error || {};
    throw new ApiError(r.status, e.code || 'http_' + r.status, e.message || r.statusText || 'request failed', data);
  }
  return data as T;
}

export function errMsg(e: unknown): string {
  if (e instanceof ApiError) return e.message.charAt(0).toUpperCase() + e.message.slice(1);
  if (e instanceof Error) return e.message;
  return String(e);
}
export const errCode = (e: unknown) => e instanceof ApiError ? e.code : '';
export const isAbort = (e: unknown) => (e as Error | null)?.name === 'AbortError';

// ---- URLs and paths ----
export const q = (p: string) => encodeURIComponent(p);
export const fileUrl = (e: Entry, inline: boolean) => '/api/fs/download?path=' + q(e.path) + (inline ? '&inline=1' : '');
export const thumbUrl = (e: Entry, size: number) => '/api/fs/thumb?path=' + q(e.path) + '&size=' + size;
export const zipUrl = (path: string) => '/api/fs/zip?path=' + q(path);
export const joinPath = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name;
export const parentOf = (p: string) => { const i = p.lastIndexOf('/'); return i <= 0 ? '/' : p.slice(0, i); };
export const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1);

// Start a download without leaving the page.
export function download(url: string): void {
  const a = document.createElement('a');
  a.href = url; a.download = '';
  document.body.append(a); a.click(); a.remove();
}
