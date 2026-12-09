// App-wide state as signals: who is signed in, where we are, view preferences.
import { effect, signal } from '@preact/signals';
import { api } from '../lib/api';
import type { DiskUsage, ServerInfo, UpdateStatus, User } from '../lib/types';
import { getThemePref, setThemePref, type ThemePref } from '../lib/theme';

function localGet(k: string): string | null { try { return localStorage.getItem('lc:' + k); } catch { return null; } }
function localSet(k: string, v: string | null): void {
  try { if (v == null) localStorage.removeItem('lc:' + k); else localStorage.setItem('lc:' + k, v); } catch { /* storage off */ }
}

// ---- session ----
export const auth = signal<'checking' | 'signed-out' | 'signed-in'>('checking');
export const user = signal<User | null>(null);
export const server = signal<ServerInfo | null>(null);

// How full the disk is. loadUsage is cheap on the server but called from many
// places (uploads, deletes, navigation), so calls close together are merged.
export const usage = signal<DiskUsage | null>(null);
let usageTimer = 0, usageLast = 0;
export function loadUsage(): void {
  if (usageTimer) return;
  const wait = Math.max(0, usageLast + 2000 - Date.now());
  usageTimer = window.setTimeout(async () => {
    usageLast = Date.now();
    try { usage.value = await api<DiskUsage>('GET', '/api/fs/usage'); } catch { /* keep the last value */ }
    usageTimer = 0;
  }, wait);
}

// Whether a newer lite-cloud release exists (the server checks GitHub daily).
export const update = signal<UpdateStatus | null>(null);
export async function loadUpdate(): Promise<void> {
  try { update.value = await api<UpdateStatus>('GET', '/api/update'); } catch { /* not important enough to report */ }
}

// ---- routing (hash based, unchanged from the old UI so bookmarks still work) ----
// #/Photos/2024 -> files at /Photos/2024; #!shares, #!trash, #!settings -> those pages.
export type Route = { view: 'files'; path: string } | { view: 'shares' } | { view: 'trash' } | { view: 'settings' };

export function parseHash(h = location.hash.slice(1)): Route {
  if (h === '!shares') return { view: 'shares' };
  if (h === '!trash') return { view: 'trash' };
  if (h === '!settings') return { view: 'settings' };
  const path = '/' + h.replace(/^\/+/, '').split('/').filter(Boolean)
    .map(s => { try { return decodeURIComponent(s); } catch { return s; } }).join('/');
  return { view: 'files', path };
}

export function hashFor(p: string): string { return '#' + (p === '/' ? '/' : p.split('/').map(encodeURIComponent).join('/')); }
export const navigate = (p: string) => { location.hash = hashFor(p); };

export const route = signal<Route>(parseHash());
window.addEventListener('hashchange', () => { route.value = parseHash(); navOpen.value = false; search.value = ''; });

// The folder the user is in (the last files route), used by search and uploads.
export const currentDir = () => route.value.view === 'files' ? route.value.path : '/';

// ---- view state ----
export const navOpen = signal(false);           // mobile sidebar
export const search = signal('');               // active search text ('' = no search)
export const refreshTick = signal(0);           // bump to reload the current view
export const refresh = () => { refreshTick.value++; };

export type SortKey = 'name' | 'mtime' | 'size';
export type Sort = { key: SortKey; desc: boolean };
const savedSort = localGet('sort');
export const sort = signal<Sort>(
  savedSort === 'mtime' ? { key: 'mtime', desc: true } :
  savedSort === 'size' ? { key: 'size', desc: true } :
  { key: (savedSort?.split(':')[0] as SortKey) || 'name', desc: savedSort?.endsWith(':desc') ?? false });
effect(() => localSet('sort', sort.value.key + ':' + (sort.value.desc ? 'desc' : 'asc')));

export const layout = signal<'list' | 'grid'>(localGet('layout') === 'grid' ? 'grid' : 'list');
effect(() => localSet('layout', layout.value === 'grid' ? 'grid' : null));

export const showHidden = signal(localGet('hidden') === '1');
effect(() => localSet('hidden', showHidden.value ? '1' : null));

export const theme = signal<ThemePref>(getThemePref());
effect(() => setThemePref(theme.value));
