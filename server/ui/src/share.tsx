// Public share page: /s/<token>. Read-only, no login.
import { render } from 'preact';
import { useEffect, useState } from 'preact/hooks';
import {
  ChevronRight, Clock, Cloud, Download, EllipsisVertical, ExternalLink, FileArchive, FolderOpen, Hourglass, LoaderCircle, Lock,
  Monitor, Moon, SearchX, Sun, TriangleAlert,
} from 'lucide-preact';
import { brandName } from './lib/brand';
import { fmtDate, fmtDateTime, fmtRelative, fmtSize, kindOf, plural } from './lib/format';
import { getThemePref, setThemePref, type ThemePref } from './lib/theme';
import type { Entry, ListResponse, ShareInfo } from './lib/types';
import { Button, LinkButton } from './ui/Button';
import { Layers } from './ui/layers';
import { openMenu } from './ui/menu';
import { Empty, FileIcon, Thumb } from './ui/misc';
import { Toaster } from './ui/toast';
import { openViewer, ViewerHost, type Urls } from './ui/viewer';

const token = location.pathname.split('/')[2];
const base = '/s/' + encodeURIComponent(token);
const q = encodeURIComponent;
const fileUrl = (e: Entry, inline: boolean) => base + '/file?path=' + q(e.path) + (inline ? '&inline=1' : '');
const thumbUrl = (e: Entry, size: number) => base + '/thumb?path=' + q(e.path) + '&size=' + size;
const urls: Urls = { file: fileUrl, thumb: thumbUrl };

type State =
  | { kind: 'loading' }
  | { kind: 'message'; icon: 'expired' | 'missing' | 'error'; title: string; text: string }
  | { kind: 'locked' }
  | { kind: 'ready'; info: ShareInfo };

const hashPath = () => { try { return decodeURIComponent(location.hash.slice(1)) || '/'; } catch { return '/'; } };

function SharePage() {
  const [state, setState] = useState<State>({ kind: 'loading' });

  const load = async () => {
    let r: Response;
    try { r = await fetch(base + '/info', { credentials: 'same-origin' }); }
    catch { return setState({ kind: 'message', icon: 'error', title: 'Could not reach the server', text: 'Check your connection and reload the page.' }); }
    if (r.status === 410) return setState({ kind: 'message', icon: 'expired', title: 'This link has expired', text: 'Ask the person who shared it for a new link.' });
    if (r.status === 404) return setState({ kind: 'message', icon: 'missing', title: 'Link not found', text: 'It may have been revoked, or the shared item was moved or deleted.' });
    if (!r.ok) return setState({ kind: 'message', icon: 'error', title: 'Something went wrong', text: 'Please try again later.' });
    const info = await r.json() as ShareInfo;
    setState(info.has_password && !info.unlocked ? { kind: 'locked' } : { kind: 'ready', info });
  };
  useEffect(() => { load(); }, []);

  const info = state.kind === 'ready' ? state.info : null;
  return (
    <>
      <header class="share-top">
        <span class="brand-mark" style={{ width: '1.75rem', height: '1.75rem' }}><Cloud /></span>
        <span class="brand-name truncate">{brandName.value}</span>
        <span class="grow" />
        <ThemeButton />
      </header>
      <main class="share-main">
        {state.kind === 'loading' && <div class="empty" style={{ border: 0 }}><LoaderCircle class="spin muted" size={24} /></div>}
        {state.kind === 'message' && (
          <Empty icon={state.icon === 'expired' ? Hourglass : state.icon === 'missing' ? SearchX : TriangleAlert} title={state.title}>{state.text}</Empty>
        )}
        {state.kind === 'locked' && <Unlock onUnlocked={load} onExpired={() => setState({ kind: 'message', icon: 'expired', title: 'This link has expired', text: 'Ask the person who shared it for a new link.' })} />}
        {info && (info.type === 'dir' ? <FolderShare info={info} onLocked={() => setState({ kind: 'locked' })} /> : <FileShare info={info} />)}
      </main>
      <ViewerHost />
      <Layers />
      <Toaster />
    </>
  );
}

function ThemeButton() {
  const [pref, setPref] = useState<ThemePref>(getThemePref());
  const set = (p: ThemePref) => { setThemePref(p); setPref(p); };
  const Icon = pref === 'light' ? Sun : pref === 'dark' ? Moon : Monitor;
  return (
    <Button variant="ghost" size="icon" aria-label="Theme" title="Theme" aria-haspopup="menu" onClick={ev => openMenu({ anchor: ev.currentTarget as HTMLElement }, [
      { label: 'Light', icon: Sun, checked: pref === 'light', onSelect: () => set('light') },
      { label: 'Dark', icon: Moon, checked: pref === 'dark', onSelect: () => set('dark') },
      { label: 'System', icon: Monitor, checked: pref === 'system', onSelect: () => set('system') },
    ], 'Theme')}><Icon /></Button>
  );
}

function Unlock({ onUnlocked, onExpired }: { onUnlocked: () => void; onExpired: () => void }) {
  const [pw, setPw] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async (ev: Event) => {
    ev.preventDefault();
    setBusy(true);
    setError('');
    const r = await fetch(base + '/unlock', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password: pw }),
    }).catch(() => null);
    setBusy(false);
    if (!r) return setError('Could not reach the server.');
    if (r.status === 204) return onUnlocked();
    if (r.status === 429) return setError('Too many attempts. Wait a few minutes and try again.');
    if (r.status === 410) return onExpired();
    setError('Wrong password.');
  };
  return (
    <div class="login-card" style={{ margin: '3rem auto 0' }}>
      <form class="card" onSubmit={submit}>
        <div class="card-header" style={{ alignItems: 'center', textAlign: 'center' }}>
          <span class="empty-icon" style={{ marginBottom: '0.25rem' }}><Lock /></span>
          <h1 class="card-title">This link is protected</h1>
          <p class="card-description">Enter the password you were given to open it.</p>
        </div>
        <div class="card-content stack">
          <div class="field">
            <label class="label" for="share-pw">Password</label>
            <input id="share-pw" class="input" type="password" autocomplete="off" required autofocus value={pw}
              aria-invalid={error ? 'true' : undefined} onInput={e => setPw(e.currentTarget.value)} />
          </div>
          {error && <p class="error-text" role="alert">{error}</p>}
          <Button type="submit" block disabled={busy || !pw}>{busy && <LoaderCircle class="spin" />}Open</Button>
        </div>
      </form>
    </div>
  );
}

function ExpiryNote({ info }: { info: ShareInfo }) {
  if (!info.expires_at) return null;
  return <span class="expiry-note" title={fmtDateTime(info.expires_at)}><Clock />Link expires {fmtRelative(info.expires_at)}</span>;
}

function FileShare({ info }: { info: ShareInfo }) {
  const e = info.entry!;
  useEffect(() => { document.title = e.name + ' · shared with you'; }, []);
  const kind = kindOf(e);
  let preview;
  if (kind === 'image') preview = <img src={fileUrl(e, true)} alt={e.name} />;
  else if (kind === 'image-thumb' && e.thumb) preview = <img src={thumbUrl(e, 1024)} alt={e.name} />;
  else if (kind === 'video') preview = <video src={fileUrl(e, true)} controls playsInline preload="metadata" />;
  else if (kind === 'audio') preview = <audio src={fileUrl(e, true)} controls preload="metadata" />;
  else preview = <FileIcon entry={e} />;
  return (
    <div class="share-file">
      <div class="card" style={{ padding: '1rem' }}>
        <div class="preview-box">{preview}</div>
        <h1 class="page-title" style={{ fontSize: '1.25rem', overflowWrap: 'anywhere' }}>{e.name}</h1>
        <p class="page-sub">{fmtSize(e.size)} · {fmtDateTime(e.mtime)}</p>
        <div class="share-actions">
          <LinkButton href={fileUrl(e, false)} download><Download />Download</LinkButton>
          {(kind === 'pdf' || kind === 'text') && <LinkButton variant="outline" href={fileUrl(e, true)} target="_blank" rel="noopener"><ExternalLink />Open</LinkButton>}
        </div>
      </div>
      <ExpiryNote info={info} />
    </div>
  );
}

function FolderShare({ info, onLocked }: { info: ShareInfo; onLocked: () => void }) {
  const rootName = info.entry!.name;
  const [path, setPath] = useState(hashPath());
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const onHash = () => setPath(hashPath());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  useEffect(() => {
    document.title = rootName + ' · shared with you';
    let live = true;
    setEntries(null);
    setError(null);
    fetch(base + '/list?path=' + q(path), { credentials: 'same-origin' }).then(async r => {
      if (!live) return;
      if (r.status === 401) return onLocked();
      if (r.status === 410) return setError('This link has expired.');
      if (!r.ok) return setError('This folder does not exist.');
      const res = await r.json() as ListResponse;
      if (live) setEntries(res.entries.filter(e => !e.name.startsWith('.')));
    }).catch(() => live && setError('Could not reach the server.'));
    return () => { live = false; };
  }, [path]);

  const parts = path.split('/').filter(Boolean);
  const open = (e: Entry) => { if (e.type === 'dir') location.hash = encodeURIComponent(e.path); else openViewer(entries!, e, urls); };
  const menu = (e: Entry, ev: MouseEvent) => {
    ev.stopPropagation();
    openMenu({ anchor: ev.currentTarget as HTMLElement }, [
      e.type === 'dir' ? { label: 'Open', icon: FolderOpen, onSelect: () => open(e) } : { label: 'Preview', icon: ExternalLink, onSelect: () => open(e) },
      e.type === 'dir'
        ? { label: 'Download as zip', icon: FileArchive, onSelect: () => { location.href = base + '/zip?path=' + q(e.path); } }
        : { label: 'Download', icon: Download, onSelect: () => { location.href = fileUrl(e, false); } },
    ], <span class="truncate">{e.name}</span>);
  };

  return (
    <>
      <div class="page-head">
        <div class="grow">
          {parts.length > 0 && <nav class="crumbs" aria-label="Breadcrumb" style={{ margin: '0 -0.375rem 0.25rem' }}>
            <a class="crumb" href="#/">{rootName}</a>
            {parts.map((p, i) => {
              const sub = '/' + parts.slice(0, i + 1).join('/');
              return (
                <span key={sub} class="row-flex" style={{ gap: '0.125rem' }}>
                  <ChevronRight class="crumb-sep" />
                  {i === parts.length - 1 ? <span class="crumb" aria-current="page">{p}</span> : <a class="crumb" href={'#' + encodeURIComponent(sub)}>{p}</a>}
                </span>
              );
            })}
          </nav>}
          <h1 class="page-title">{parts.length ? parts[parts.length - 1] : rootName}</h1>
          <p class="page-sub">Shared with you{entries ? ' · ' + plural(entries.length, 'item') : ''}</p>
        </div>
        <LinkButton href={base + '/zip?path=' + q(path)}><Download />Download all</LinkButton>
      </div>
      {error ? <Empty icon={SearchX} title={error} />
        : entries == null ? <div class="empty" style={{ border: 0 }}><LoaderCircle class="spin muted" size={24} /></div>
        : !entries.length ? <Empty icon={FolderOpen} title="This folder is empty" />
        : (
          <div class="filelist" role="table" aria-label="Files">
            <div class="filelist-head" role="row">
              <span role="columnheader">Name</span><span role="columnheader" class="num">Size</span><span role="columnheader">Modified</span><span />
            </div>
            {entries.map(e => (
              <div key={e.path} class="entry" role="row" tabIndex={0} onClick={() => open(e)}
                onKeyDown={ev => { if (ev.key === 'Enter' && ev.target === ev.currentTarget) open(e); }}>
                <span class="entry-main" role="cell">
                  <Thumb entry={e} src={e.thumb ? thumbUrl(e, 128) : null} />
                  <span class="grow">
                    <span class="entry-name truncate">{e.name}</span>
                    <span class="entry-meta truncate">{(e.type === 'dir' ? '' : fmtSize(e.size) + ' · ') + fmtDate(e.mtime)}</span>
                  </span>
                </span>
                <span class="cell num" role="cell">{e.type === 'dir' ? '—' : fmtSize(e.size)}</span>
                <span class="cell" role="cell" title={fmtDateTime(e.mtime)}>{fmtDate(e.mtime)}</span>
                <span class="actions" role="cell">
                  <Button variant="ghost" size="icon-sm" aria-label={'Actions for ' + e.name} aria-haspopup="menu" onClick={ev => menu(e, ev)}><EllipsisVertical /></Button>
                </span>
              </div>
            ))}
          </div>
        )}
      <div style={{ textAlign: 'center' }}><ExpiryNote info={info} /></div>
    </>
  );
}

render(<SharePage />, document.getElementById('root')!);
