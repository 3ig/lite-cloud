// The instance's name and primary colour. The colour itself comes from the
// server-generated /brand.css; here we only keep the name and the choice.
import { signal } from '@preact/signals';

export const DEFAULT_NAME = 'lite-cloud';

// The server writes the name into <title> ("Name" or "Shared with you · Name"),
// so it's right from the first render, before any request.
function nameFromTitle(): string {
  const t = document.title;
  const i = t.lastIndexOf(' · ');
  return (i >= 0 ? t.slice(i + 3) : t).trim() || DEFAULT_NAME;
}

export const brandName = signal(nameFromTitle());
export const accent = signal('default');

export function setBrand(info: { name?: string; accent?: string }): void {
  if (info.name) brandName.value = info.name;
  if (info.accent) accent.value = info.accent;
}

/** Fetch the current name and colour (for pages that are signed out). */
export async function loadBrand(): Promise<void> {
  try {
    const r = await fetch('/api/info', { credentials: 'same-origin' });
    if (r.ok) setBrand(await r.json());
  } catch { /* keep what we have */ }
}

/** Reload /brand.css after the colour changed. */
export function reloadBrandCss(): void {
  const link = document.querySelector<HTMLLinkElement>('link[href^="/brand.css"]');
  if (link) link.href = '/brand.css?v=' + Date.now();
}

/** Accent presets as offered in Settings, with a swatch colour each (the server owns the real values). */
export const accentPresets: { id: string; label: string; swatch: string }[] = [
  { id: 'default', label: 'Neutral', swatch: 'oklch(0.21 0.006 285.885)' },
  { id: 'blue', label: 'Blue', swatch: 'oklch(0.546 0.245 262.881)' },
  { id: 'violet', label: 'Violet', swatch: 'oklch(0.541 0.281 293.009)' },
  { id: 'rose', label: 'Rose', swatch: 'oklch(0.586 0.253 17.585)' },
  { id: 'red', label: 'Red', swatch: 'oklch(0.577 0.245 27.325)' },
  { id: 'orange', label: 'Orange', swatch: 'oklch(0.646 0.222 41.116)' },
  { id: 'yellow', label: 'Yellow', swatch: 'oklch(0.795 0.184 86.047)' },
  { id: 'green', label: 'Green', swatch: 'oklch(0.527 0.154 150.069)' },
  { id: 'teal', label: 'Teal', swatch: 'oklch(0.6 0.118 184.704)' },
];
