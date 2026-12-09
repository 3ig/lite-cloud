// What you can do with a file or folder: the ⋮ / right-click menu and the dialogs behind it.
import { useEffect, useState } from 'preact/hooks';
import {
  Check, Copy, CornerLeftUp, Download, ExternalLink, Eye, Folder, FolderInput, FolderOpen, Link2, LoaderCircle, Lock,
  Pencil, Share2, Trash2,
} from 'lucide-preact';
import { api, download, errCode, errMsg, fileUrl, joinPath, parentOf, q, thumbUrl, zipUrl } from '../lib/api';
import { fmtDateTime, fmtRelative, fmtSize, plural } from '../lib/format';
import type { Entry, ListResponse, Share } from '../lib/types';
import { Button } from '../ui/Button';
import { Dialog, confirmDialog, openDialog, promptDialog } from '../ui/dialog';
import { openMenu } from '../ui/menu';
import { copyText, toast } from '../ui/toast';
import { openViewer, type Urls } from '../ui/viewer';
import { navigate, refresh, server, showHidden } from './state';

export const urls: Urls = { file: fileUrl, thumb: thumbUrl };

export function openEntry(e: Entry, list: Entry[]): void {
  if (e.type === 'dir') navigate(e.path);
  else openViewer(list, e, urls);
}

type Where = { anchor: HTMLElement } | { x: number; y: number };

export function entryMenu(e: Entry, list: Entry[], where: Where, opts: { showInFolder?: boolean } = {}): void {
  const isDir = e.type === 'dir';
  openMenu('anchor' in where ? { anchor: where.anchor, align: 'end' } : where, [
    isDir ? { label: 'Open', icon: FolderOpen, onSelect: () => navigate(e.path) }
      : { label: 'Preview', icon: Eye, onSelect: () => openViewer(list, e, urls) },
    isDir ? { label: 'Download as zip', icon: Download, onSelect: () => download(zipUrl(e.path)) }
      : { label: 'Download', icon: Download, onSelect: () => download(fileUrl(e, false)) },
    opts.showInFolder && { label: 'Show in folder', icon: Folder, onSelect: () => navigate(parentOf(e.path)) },
    'separator',
    { label: 'Share link…', icon: Share2, onSelect: () => shareDialog(e) },
    { label: 'Rename…', icon: Pencil, onSelect: () => renameEntry(e), shortcut: 'F2' },
    { label: 'Move to…', icon: FolderInput, onSelect: () => moveEntry(e) },
    'separator',
    { label: 'Move to trash', icon: Trash2, onSelect: () => deleteEntry(e), destructive: true, shortcut: 'Del' },
  ], <><span class="truncate">{e.name}</span>{isDir ? 'Folder' : fmtSize(e.size)} · {fmtDateTime(e.mtime)}</>);
}

const validName = (v: string) => v.includes('/') ? 'Names cannot contain "/"' : v === '.' || v === '..' ? 'That name is not allowed' : null;

export async function renameEntry(e: Entry): Promise<void> {
  const name = await promptDialog({ title: 'Rename', label: 'Name', value: e.name, confirm: 'Rename', selectStem: e.type === 'file', validate: validName });
  if (!name || name === e.name) return;
  try {
    await api<Entry>('POST', '/api/fs/move', { from: e.path, to: joinPath(parentOf(e.path), name) });
    toast.success(`Renamed to "${name}"`);
    refresh();
  } catch (err) { toast.error(errCode(err) === 'exists' ? `Something named "${name}" is already there` : errMsg(err)); }
}

export async function newFolder(dir: string): Promise<void> {
  const name = await promptDialog({ title: 'New folder', label: 'Name', placeholder: 'Untitled folder', confirm: 'Create', validate: validName });
  if (!name) return;
  try {
    await api<Entry>('POST', '/api/fs/mkdir', { path: joinPath(dir, name) });
    toast.success(`Created "${name}"`);
    refresh();
  } catch (err) { toast.error(errCode(err) === 'exists' ? `"${name}" already exists` : errMsg(err)); }
}

export async function moveEntry(e: Entry): Promise<void> {
  const dest = await pickFolder(`Move "${e.name}"`, parentOf(e.path), e.type === 'dir' ? e.path : null);
  if (dest == null || dest === parentOf(e.path)) return;
  try {
    await api<Entry>('POST', '/api/fs/move', { from: e.path, to: joinPath(dest, e.name) });
    toast.success(`Moved to ${dest === '/' ? 'Files' : dest}`);
    refresh();
  } catch (err) { toast.error(errCode(err) === 'exists' ? 'The destination already has an item with that name' : errMsg(err)); }
}

export async function deleteEntry(e: Entry): Promise<void> {
  const days = server.value?.trash_days || 30;
  const ok = await confirmDialog({
    title: `Move "${e.name}" to the trash?`,
    description: `${e.type === 'dir' ? 'The folder and everything in it' : 'The file'} can be restored from the trash for ${days} days.`,
    confirm: 'Move to trash', destructive: true,
  });
  if (!ok) return;
  try {
    await api('POST', '/api/fs/delete', { path: e.path });
    toast.success(`"${e.name}" moved to the trash`);
    refresh();
  } catch (err) { toast.error(errMsg(err)); }
}

// ---- folder picker ----

interface PickOpts { description?: string; confirm?: string }

/** Ask for a folder, starting in start; exclude (and what's inside it) can't be chosen. */
export function pickFolder(title: string, start: string, exclude: string | null, opts: PickOpts = {}): Promise<string | null> {
  return openDialog<string | null>(done => <FolderPicker title={title} start={start} exclude={exclude} opts={opts} done={done} />, null);
}

function FolderPicker({ title, start, exclude, opts, done }: { title: string; start: string; exclude: string | null; opts: PickOpts; done: (v: string | null) => void }) {
  const [cur, setCur] = useState(start);
  const [dirs, setDirs] = useState<Entry[] | null>(null);
  useEffect(() => {
    let live = true;
    setDirs(null);
    api<ListResponse>('GET', '/api/fs/list?path=' + q(cur))
      .then(res => { if (live) setDirs(res.entries.filter(x => x.type === 'dir' && x.path !== exclude && (showHidden.value || !x.name.startsWith('.')))); })
      .catch(err => { toast.error(errMsg(err)); if (live && cur !== '/') setCur('/'); });
    return () => { live = false; };
  }, [cur]);
  const blocked = !!exclude && (cur === exclude || cur.startsWith(exclude + '/'));
  return (
    <Dialog title={title} description={opts.description ?? 'Choose the folder to move it to.'} onClose={() => done(null)}
      footer={<>
        <Button variant="outline" onClick={() => done(null)}>Cancel</Button>
        <Button disabled={blocked} onClick={() => done(cur)}>{opts.confirm ?? 'Move here'}</Button>
      </>}>
      <div class="picker">
        <div class="picker-head">
          <Button variant="ghost" size="icon-sm" aria-label="Up one folder" disabled={cur === '/'} onClick={() => setCur(parentOf(cur))}><CornerLeftUp /></Button>
          <span class="truncate" style={{ fontWeight: 500 }}>{cur === '/' ? 'Files' : cur}</span>
        </div>
        <div class="picker-list" role="listbox" aria-label="Folders">
          {dirs == null ? <div class="picker-empty"><LoaderCircle class="spin" size={18} style={{ margin: '0 auto' }} /></div>
            : !dirs.length ? <div class="picker-empty">No folders here</div>
            : dirs.map(d => (
              <button key={d.path} type="button" class="menu-item" data-autofocus={d === dirs[0] ? true : undefined} onClick={() => setCur(d.path)}>
                <Folder /><span class="truncate">{d.name}</span>
              </button>
            ))}
        </div>
      </div>
    </Dialog>
  );
}

// ---- share links ----

export function shareDialog(e: Entry): void {
  openDialog<null>(done => <ShareDialog e={e} close={() => done(null)} />, null);
}

const expiryOptions = [
  { value: '3600', label: '1 hour' },
  { value: '86400', label: '1 day' },
  { value: '604800', label: '7 days' },
  { value: '2592000', label: '30 days' },
  { value: '0', label: 'Never' },
  { value: 'custom', label: 'Pick a date…' },
];

function ShareDialog({ e, close }: { e: Entry; close: () => void }) {
  const [expiry, setExpiry] = useState('604800');
  const [custom, setCustom] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState<Share | null>(null);
  const [existing, setExisting] = useState<Share[]>([]);

  const load = () => api<{ shares: Share[] }>('GET', '/api/shares?path=' + q(e.path)).then(r => setExisting(r.shares)).catch(() => {});
  useEffect(() => { load(); }, []);

  const submit = async (ev: Event) => {
    ev.preventDefault();
    const body: { path: string; expires_at?: string; expires_in?: number; password?: string } = { path: e.path };
    if (expiry === 'custom') {
      if (!custom) { toast.error('Pick a date for the link to expire'); return; }
      body.expires_at = new Date(custom).toISOString();
    } else if (expiry !== '0') body.expires_in = Number(expiry);
    if (password) body.password = password;
    setBusy(true);
    try {
      const sh = await api<Share>('POST', '/api/shares', body);
      setCreated(sh);
      setPassword('');
      load();
      // Copy right away when the browser allows it; the Copy button is there otherwise.
      navigator.clipboard?.writeText(sh.url).then(() => toast.success('Link copied to the clipboard'), () => {});
    } catch (err) { toast.error(errMsg(err)); }
    setBusy(false);
  };

  return (
    <Dialog wide title={`Share "${e.name}"`} onClose={close}
      description={`Anyone with the link can ${e.type === 'dir' ? 'browse and download this folder' : 'view and download this file'}. They can't change anything.`}>
      {created && (
        <div class="alert alert-success">
          <Check />
          <div class="grow stack-sm">
            <span class="alert-title">Link created</span>
            <div class="code-box">
              <span>{created.url}</span>
              <Button variant="ghost" size="icon-sm" aria-label="Copy link" onClick={() => copyText(created.url)}><Copy /></Button>
              {'share' in navigator && <Button variant="ghost" size="icon-sm" aria-label="Share" onClick={() => navigator.share({ title: e.name, url: created.url }).catch(() => {})}><Share2 /></Button>}
            </div>
          </div>
        </div>
      )}
      <form class="stack" onSubmit={submit}>
        <div class="field">
          <label class="label" for="share-expiry">Expires after</label>
          <select id="share-expiry" class="select" value={expiry} onChange={ev => setExpiry(ev.currentTarget.value)}>
            {expiryOptions.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
          </select>
          {expiry === 'custom' && <input class="input" type="datetime-local" aria-label="Expiry date" value={custom} onInput={ev => setCustom(ev.currentTarget.value)} />}
        </div>
        <div class="field">
          <label class="label" for="share-pw">Password <span class="muted" style={{ fontWeight: 400 }}>(optional)</span></label>
          <input id="share-pw" class="input" type="text" autocomplete="off" autocapitalize="none" spellcheck={false}
            placeholder="No password" value={password} onInput={ev => setPassword(ev.currentTarget.value)} />
        </div>
        <div class="dialog-foot">
          <Button variant="outline" onClick={close}>Done</Button>
          <Button type="submit" disabled={busy}>{busy ? <LoaderCircle class="spin" /> : <Link2 />}Create link</Button>
        </div>
      </form>
      {existing.length > 0 && (
        <div class="stack-sm">
          <span class="label">{plural(existing.length, 'existing link')}</span>
          <div class="items">{existing.map(sh => <ShareItem key={sh.token} sh={sh} onChange={load} compact />)}</div>
        </div>
      )}
    </Dialog>
  );
}

export function shareSummary(sh: Share): string {
  return sh.expires_at ? (sh.expired ? 'Expired ' : 'Expires ') + fmtRelative(sh.expires_at) : 'Never expires';
}

export function ShareItem({ sh, onChange, compact }: { sh: Share; onChange: () => void; compact?: boolean }) {
  const revoke = async () => {
    const ok = await confirmDialog({ title: 'Revoke this link?', description: 'Anyone who has it loses access right away. This cannot be undone.', confirm: 'Revoke', destructive: true });
    if (!ok) return;
    try { await api('DELETE', '/api/shares/' + sh.token); toast.success('Link revoked'); onChange(); }
    catch (err) { toast.error(errMsg(err)); }
  };
  return (
    <div class={'item' + (compact ? ' no-icon' : '')}>
      {!compact && <span class={'thumb ' + (sh.is_dir ? 'dir' : 'other')}>{sh.is_dir ? <Folder /> : <Link2 />}</span>}
      <div class="item-body">
        <span class="item-title truncate" title={sh.path}>{compact ? sh.url.replace(/^https?:\/\//, '') : sh.path}</span>
        <span class="item-meta">
          <span class={'sep' + (sh.expired ? ' badge badge-destructive' : '')}>{shareSummary(sh)}</span>
          <span class="sep">{plural(sh.downloads, 'download')}</span>
          {sh.has_password && <span class="badge"><Lock />Password</span>}
        </span>
      </div>
      <div class="item-actions">
        <Button variant="ghost" size="icon-sm" aria-label="Copy link" title="Copy link" onClick={() => copyText(sh.url)}><Copy /></Button>
        <Button variant="ghost" size="icon-sm" aria-label="Open link" title="Open link" onClick={() => window.open(sh.url, '_blank', 'noopener')}><ExternalLink /></Button>
        <Button variant="ghost-destructive" size="sm" onClick={revoke}>Revoke</Button>
      </div>
    </div>
  );
}
