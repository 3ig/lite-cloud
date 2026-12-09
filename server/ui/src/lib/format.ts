// Formatting and file-type helpers shared by both pages.
import type { Entry } from './types';

export function fmtSize(n: number | null | undefined): string {
  if (n == null) return '';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i === 0 ? n : n.toFixed(n < 10 ? 1 : 0)) + ' ' + u[i];
}

// Short and friendly: "14:05" today, "Yesterday", "3 Mar", "3 Mar 2023".
export function fmtDate(s: string | null | undefined): string {
  if (!s) return '';
  const d = new Date(s);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  const y = new Date(now); y.setDate(now.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return 'Yesterday';
  return d.toLocaleDateString([], d.getFullYear() === now.getFullYear()
    ? { day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short', year: 'numeric' });
}

export function fmtDay(s: string | null | undefined): string {
  return s ? new Date(s).toLocaleDateString([], { dateStyle: 'medium' }) : '';
}

export function fmtDateTime(s: string | null | undefined): string {
  if (!s) return '';
  return new Date(s).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

// "in 3 days", "2 hours ago"
export function fmtRelative(s: string): string {
  const diff = (Date.parse(s) - Date.now()) / 1000;
  const rtf = new Intl.RelativeTimeFormat([], { numeric: 'auto' });
  const abs = Math.abs(diff);
  if (abs < 60) return rtf.format(Math.round(diff), 'second');
  if (abs < 3600) return rtf.format(Math.round(diff / 60), 'minute');
  if (abs < 86400) return rtf.format(Math.round(diff / 3600), 'hour');
  if (abs < 86400 * 45) return rtf.format(Math.round(diff / 86400), 'day');
  return rtf.format(Math.round(diff / (86400 * 30)), 'month');
}

export const plural = (n: number, word: string) => n + ' ' + word + (n === 1 ? '' : 's');

export type Kind = 'dir' | 'image' | 'image-thumb' | 'video' | 'audio' | 'pdf' | 'text' | 'other';

// The fields kindOf looks at (trash items have no mime).
export type Typed = Pick<Entry, 'name' | 'type'> & { mime?: string };

export const extOf = (name: string) => {
  const i = name.lastIndexOf('.');
  return i > 0 ? name.slice(i + 1).toLowerCase() : '';
};

// How the viewer shows a file.
export function kindOf(entry: Typed): Kind {
  if (entry.type === 'dir') return 'dir';
  const m = entry.mime || '';
  const ext = extOf(entry.name);
  if (['heic', 'heif', 'tif', 'tiff'].includes(ext)) return 'image-thumb';
  if (m.startsWith('image/')) return 'image';
  if (m.startsWith('video/')) return 'video';
  if (m.startsWith('audio/')) return 'audio';
  if (m === 'application/pdf') return 'pdf';
  if (m.startsWith('text/') || ['application/json', 'application/xml', 'application/x-subrip'].includes(m)) return 'text';
  return 'other';
}

// Which icon and colour a file gets in lists.
export type IconKind = 'dir' | 'image' | 'video' | 'audio' | 'pdf' | 'archive' | 'doc' | 'sheet' | 'slides' | 'code' | 'apk' | 'text' | 'other';

const extKinds: Record<string, IconKind> = {
  jpg: 'image', jpeg: 'image', png: 'image', gif: 'image', webp: 'image', bmp: 'image', svg: 'image', heic: 'image', heif: 'image', tif: 'image', tiff: 'image', avif: 'image',
  mp4: 'video', mkv: 'video', mov: 'video', avi: 'video', webm: 'video', m4v: 'video',
  mp3: 'audio', flac: 'audio', wav: 'audio', ogg: 'audio', m4a: 'audio', aac: 'audio', opus: 'audio',
  pdf: 'pdf',
  zip: 'archive', '7z': 'archive', rar: 'archive', gz: 'archive', tar: 'archive', xz: 'archive', bz2: 'archive', zst: 'archive',
  doc: 'doc', docx: 'doc', odt: 'doc', rtf: 'doc', pages: 'doc',
  xls: 'sheet', xlsx: 'sheet', ods: 'sheet', csv: 'sheet', numbers: 'sheet',
  ppt: 'slides', pptx: 'slides', odp: 'slides', key: 'slides',
  js: 'code', ts: 'code', go: 'code', py: 'code', sh: 'code', json: 'code', html: 'code', css: 'code', yml: 'code', yaml: 'code', toml: 'code', xml: 'code', kt: 'code', java: 'code', c: 'code', h: 'code', rs: 'code',
  apk: 'apk',
  txt: 'text', md: 'text', log: 'text', srt: 'text',
};

export function iconKind(entry: Typed): IconKind {
  if (entry.type === 'dir') return 'dir';
  const byExt = extKinds[extOf(entry.name)];
  if (byExt) return byExt;
  const k = kindOf(entry);
  if (k === 'image' || k === 'image-thumb') return 'image';
  if (k === 'video' || k === 'audio' || k === 'pdf' || k === 'text') return k;
  return 'other';
}
