// Light / dark / system theme. The choice is kept in localStorage and applied as
// data-theme on <html>. theme.ts (a tiny script in <head>) runs this before the
// first paint so the page never flashes the wrong colours.

export type ThemePref = 'system' | 'light' | 'dark';
const KEY = 'lc:theme';
const dark = () => matchMedia('(prefers-color-scheme: dark)');

export function getThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(KEY);
    if (v === 'light' || v === 'dark') return v;
  } catch { /* storage off */ }
  return 'system';
}

export function resolveTheme(pref: ThemePref): 'light' | 'dark' {
  return pref === 'system' ? (dark().matches ? 'dark' : 'light') : pref;
}

export function applyTheme(pref: ThemePref): void {
  const t = resolveTheme(pref);
  document.documentElement.dataset.theme = t;
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute('content', t === 'dark' ? '#09090b' : '#ffffff');
}

export function setThemePref(pref: ThemePref): void {
  try { if (pref === 'system') localStorage.removeItem(KEY); else localStorage.setItem(KEY, pref); } catch { /* storage off */ }
  applyTheme(pref);
}

// Follow the OS setting while the preference is "system".
export function watchSystemTheme(): void {
  dark().addEventListener('change', () => { if (getThemePref() === 'system') applyTheme('system'); });
}
