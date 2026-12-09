// Full-screen viewer for photos, video, music, PDFs and text, shared by the app
// and the public share page. Arrow keys / swipe move between files, Escape or
// the browser's Back button closes.
import { signal } from '@preact/signals';
import { useEffect, useRef, useState } from 'preact/hooks';
import { ChevronLeft, ChevronRight, Download, ExternalLink, X } from 'lucide-preact';
import type { Entry } from '../lib/types';
import { fmtDateTime, fmtSize, kindOf } from '../lib/format';
import { hasLayers } from './layers';
import { Button, LinkButton } from './Button';
import { FileIcon } from './misc';

// How the viewer builds URLs: the app uses /api/fs/..., a share page /s/<token>/...
export interface Urls {
  file(e: Entry, inline: boolean): string;
  thumb(e: Entry, size: number): string;
}

const current = signal<{ items: Entry[]; index: number; urls: Urls } | null>(null);

export function openViewer(items: Entry[], entry: Entry, urls: Urls): void {
  const files = items.filter(e => e.type === 'file');
  current.value = { items: files, index: Math.max(0, files.indexOf(entry)), urls };
  history.pushState({ viewer: true }, '');
}

function closeViewer(fromPop = false): void {
  if (!current.value) return;
  current.value = null;
  if (!fromPop && history.state?.viewer) history.back();
}

export function ViewerHost() {
  useEffect(() => {
    const onPop = () => closeViewer(true);
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);
  const v = current.value;
  return v ? <Viewer key="viewer" {...v} /> : null;
}

function Viewer({ items, index, urls }: { items: Entry[]; index: number; urls: Urls }) {
  const [i, setI] = useState(index);
  const e = items[i];
  const kind = kindOf(e);
  const go = (d: number) => setI(n => Math.min(items.length - 1, Math.max(0, n + d)));
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      if (hasLayers()) return;
      if (ev.key === 'Escape') closeViewer();
      else if (ev.key === 'ArrowLeft') go(-1);
      else if (ev.key === 'ArrowRight') go(1);
    };
    document.addEventListener('keydown', onKey);
    const html = document.documentElement, prev = html.style.overflow;
    html.style.overflow = 'hidden';
    ref.current?.focus();
    return () => { document.removeEventListener('keydown', onKey); html.style.overflow = prev; };
  }, []);

  // Preload the neighbours of an image so swiping feels instant.
  useEffect(() => {
    for (const n of [items[i - 1], items[i + 1]]) {
      if (n && kindOf(n) === 'image') new Image().src = urls.file(n, true);
    }
  }, [i]);

  // Swipe between files (one finger, mostly horizontal, not while zoomed).
  const touch = useRef<{ x: number; y: number } | null>(null);
  const onTouchStart = (ev: TouchEvent) => {
    touch.current = ev.touches.length === 1 && kind !== 'pdf' && kind !== 'text' ? { x: ev.touches[0].clientX, y: ev.touches[0].clientY } : null;
  };
  const onTouchEnd = (ev: TouchEvent) => {
    const s = touch.current;
    touch.current = null;
    if (!s || (window.visualViewport && window.visualViewport.scale > 1.05)) return;
    const dx = ev.changedTouches[0].clientX - s.x, dy = ev.changedTouches[0].clientY - s.y;
    if (Math.abs(dx) > 60 && Math.abs(dx) > 2 * Math.abs(dy)) go(dx < 0 ? 1 : -1);
  };

  const meta = [items.length > 1 ? `${i + 1} of ${items.length}` : '', fmtSize(e.size), fmtDateTime(e.mtime)].filter(Boolean).join(' · ');

  return (
    <div ref={ref} class="viewer" role="dialog" aria-modal="true" aria-label={e.name} tabIndex={-1}>
      <div class="viewer-bar">
        <Button variant="ghost" size="icon" aria-label="Close" onClick={() => closeViewer()}><X /></Button>
        <div class="viewer-title">
          <span class="name truncate">{e.name}</span>
          <span class="meta truncate">{meta}</span>
        </div>
        {(kind === 'pdf' || kind === 'text') && (
          <LinkButton variant="ghost" size="icon" href={urls.file(e, true)} target="_blank" rel="noopener" aria-label="Open in a new tab" title="Open in a new tab"><ExternalLink /></LinkButton>
        )}
        <LinkButton variant="ghost" size="icon" href={urls.file(e, false)} download aria-label="Download" title="Download"><Download /></LinkButton>
      </div>
      <div class="viewer-body" onTouchStart={onTouchStart} onTouchEnd={onTouchEnd}>
        <Content key={e.path} e={e} urls={urls} />
        {i > 0 && <button type="button" class="viewer-nav prev" aria-label="Previous" onClick={() => go(-1)}><ChevronLeft /></button>}
        {i < items.length - 1 && <button type="button" class="viewer-nav next" aria-label="Next" onClick={() => go(1)}><ChevronRight /></button>}
      </div>
    </div>
  );
}

function Content({ e, urls }: { e: Entry; urls: Urls }) {
  const kind = kindOf(e);
  if (kind === 'image') return <img src={urls.file(e, true)} alt={e.name} />;
  if (kind === 'image-thumb') return <img src={urls.thumb(e, 1024)} alt={e.name} />;
  if (kind === 'video') return <video src={urls.file(e, true)} controls autoplay playsInline preload="metadata" />;
  if (kind === 'audio') {
    return (
      <div class="nopreview">
        <span class="big"><FileIcon entry={e} /></span>
        <span class="name">{e.name}</span>
        <audio src={urls.file(e, true)} controls autoplay preload="metadata" />
      </div>
    );
  }
  if (kind === 'pdf' && !matchMedia('(hover: none)').matches) return <iframe src={urls.file(e, true)} title={e.name} />;
  if (kind === 'text' && e.size < 2 * 1024 * 1024) return <TextFile url={urls.file(e, true)} />;
  return (
    <div class="nopreview">
      <span class="big"><FileIcon entry={e} /></span>
      <span class="name">{e.name}</span>
      <span class="meta">{kind === 'pdf' ? 'PDF' : 'No preview for this file type'} · {fmtSize(e.size)}</span>
      {kind === 'pdf'
        ? <LinkButton href={urls.file(e, true)} target="_blank" rel="noopener"><ExternalLink />Open PDF</LinkButton>
        : <LinkButton href={urls.file(e, false)} download><Download />Download</LinkButton>}
    </div>
  );
}

function TextFile({ url }: { url: string }) {
  const [text, setText] = useState('Loading…');
  useEffect(() => {
    const ctl = new AbortController();
    fetch(url, { credentials: 'same-origin', signal: ctl.signal })
      .then(r => r.ok ? r.text() : Promise.reject(r.status))
      .then(setText, err => { if ((err as Error)?.name !== 'AbortError') setText('Could not load the file.'); });
    return () => ctl.abort();
  }, [url]);
  return <pre>{text}</pre>;
}
