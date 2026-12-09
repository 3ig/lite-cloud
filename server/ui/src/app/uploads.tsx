// Chunked, resumable uploads and the panel that shows them.
//
// Files go in chunks of the server's chunk_size (32 MiB), three files at a time.
// The upload id is kept in localStorage per file, so after a dropped connection or
// a reload, uploading the same file to the same folder continues where it stopped.
// Dropped folders keep their structure: missing folders are created on the way.
import { computed, signal } from '@preact/signals';
import { useState } from 'preact/hooks';
import {
  ChevronDown, ChevronUp, CircleAlert, CircleCheck, FolderOpen, LoaderCircle, RotateCcw, X,
} from 'lucide-preact';
import { api, ApiError, errCode, errMsg, joinPath, parentOf, unauthorized } from '../lib/api';
import { fmtSize, plural } from '../lib/format';
import type { PickResult } from '../lib/picked';
import type { ErrorBody, Upload } from '../lib/types';
import { Dialog, openDialog } from '../ui/dialog';
import { Button } from '../ui/Button';
import { Thumb } from '../ui/misc';
import { toast } from '../ui/toast';
import { loadUsage, navigate, refresh, route } from './state';

type Status = 'queued' | 'uploading' | 'retrying' | 'conflict' | 'done' | 'cancelled' | 'skipped' | 'error';

export interface UploadView {
  uid: number;
  name: string;
  target: string;
  size: number;
  sent: number;
  rate: number;
  status: Status;
  error?: string;
}

/** Files added together (one drop or one pick) share a choice for name conflicts. */
interface Batch { dir: string; conflict: 'ask' | 'replace' | 'skip'; pending: number }

// Runtime data that doesn't belong in the rendered state.
interface Job { file: File; batch: Batch; overwrite: boolean; id?: string; xhr?: XMLHttpRequest; cancelled: boolean }

const PARALLEL = 3;

export const uploads = signal<UploadView[]>([]);
const jobs = new Map<number, Job>();
const queue: number[] = [];
let workers = 0;
let nextUid = 1;

const isBusy = (s: Status) => s === 'queued' || s === 'uploading' || s === 'retrying' || s === 'conflict';
const active = computed(() => uploads.value.filter(u => isBusy(u.status)));
export const isUploading = () => active.value.length > 0;

function patch(uid: number, p: Partial<UploadView>): void {
  uploads.value = uploads.value.map(u => u.uid === uid ? { ...u, ...p } : u);
}
const get = (uid: number) => uploads.value.find(u => u.uid === uid)!;

function localGet(k: string) { try { return localStorage.getItem('lc:' + k); } catch { return null; } }
function localSet(k: string, v: string | null) {
  try { if (v == null) localStorage.removeItem('lc:' + k); else localStorage.setItem('lc:' + k, v); } catch { /* storage off */ }
}
const uploadKey = (file: File, target: string) => 'up:' + target + ':' + file.size + ':' + file.lastModified;

// ---- folders ----

// Folders created (or being created) in this page's lifetime, by absolute path.
const madeDirs = new Map<string, Promise<void>>();

function ensureDir(path: string): Promise<void> {
  if (path === '/') return Promise.resolve();
  let p = madeDirs.get(path);
  if (!p) {
    p = api('POST', '/api/fs/mkdir', { path, parents: true }).then(() => {}, err => { madeDirs.delete(path); throw err; });
    madeDirs.set(path, p);
  }
  return p;
}

// ---- queue ----

/** Queue files (with relative paths) for upload into dir. */
export function addUploads(pick: PickResult | File[], dir: string): void {
  const p: PickResult = Array.isArray(pick) ? { files: pick.map(file => ({ file, rel: file.name })), dirs: [] } : pick;
  if (!p.files.length && !p.dirs.length) return;
  const batch: Batch = { dir, conflict: 'ask', pending: p.files.length };
  // Folders that end up empty still get created.
  const fileDirs = new Set(p.files.map(f => parentOf('/' + f.rel)));
  const emptyDirs = p.dirs.filter(d => ![...fileDirs].some(fd => fd === '/' + d || fd.startsWith('/' + d + '/')));
  if (emptyDirs.length) {
    Promise.all(emptyDirs.map(d => ensureDir(joinPath(dir, d))))
      .then(() => refreshFor(joinPath(dir, emptyDirs[0])))
      .catch(err => toast.error('Could not create a folder: ' + errMsg(err)));
  }
  const added: UploadView[] = p.files.map(({ file, rel }) => {
    const uid = nextUid++;
    jobs.set(uid, { file, batch, overwrite: false, cancelled: false });
    queue.push(uid);
    return { uid, name: file.name, target: joinPath(dir, rel), size: file.size, sent: 0, rate: 0, status: 'queued' };
  });
  // A new round of uploads starts with a fresh total: finished rows from the last one go.
  const keep = isUploading() ? uploads.value : uploads.value.filter(u => u.status === 'error');
  if (!isUploading()) for (const u of uploads.value) if (u.status !== 'error') jobs.delete(u.uid);
  uploads.value = [...keep, ...added];
  panelOpen.value = true;
  collapsed.value = false;
  pump();
}

function pump(): void {
  while (workers < PARALLEL && queue.length) {
    workers++;
    worker().finally(() => { workers--; });
  }
}

async function worker(): Promise<void> {
  while (queue.length) {
    const uid = queue.shift()!;
    const job = jobs.get(uid);
    if (!job || job.cancelled) continue;
    try { await run(uid, job); }
    catch (err) {
      if (job.cancelled) continue;
      patch(uid, { status: 'error', error: errMsg(err), rate: 0 });
    }
  }
}

function cancel(uid: number): void {
  const job = jobs.get(uid);
  if (!job || !isBusy(get(uid).status)) return;
  job.cancelled = true;
  job.xhr?.abort();
  if (job.id) api('DELETE', '/api/uploads/' + job.id).catch(() => {});
  localSet(uploadKey(job.file, get(uid).target), null);
  patch(uid, { status: 'cancelled', rate: 0 });
}

function cancelAll(): void {
  for (const u of active.value) cancel(u.uid);
}

function retry(uid: number): void {
  const job = jobs.get(uid);
  if (!job) return;
  job.cancelled = false;
  patch(uid, { status: 'queued', error: undefined });
  queue.push(uid);
  pump();
}

function retryFailed(): void {
  for (const u of uploads.value) if (u.status === 'error') retry(u.uid);
}

function remove(uid: number): void {
  jobs.delete(uid);
  uploads.value = uploads.value.filter(u => u.uid !== uid);
}

function clearFinished(): void {
  for (const u of uploads.value) if (!isBusy(u.status) && u.status !== 'error') jobs.delete(u.uid);
  uploads.value = uploads.value.filter(u => isBusy(u.status) || u.status === 'error');
}

const sleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

// Refresh the open folder (once per burst) when an upload lands in it or below it.
let refreshTimer = 0;
function refreshFor(target: string): void {
  const r = route.value;
  if (r.view !== 'files') return;
  const parent = parentOf(target);
  if (parent !== r.path && !parent.startsWith(r.path === '/' ? '/' : r.path + '/')) return;
  clearTimeout(refreshTimer);
  refreshTimer = window.setTimeout(refresh, 300);
}

// ---- name conflicts ----

let conflictChain: Promise<unknown> = Promise.resolve();

/** Ask what to do with an existing file. Questions from parallel uploads wait in line. */
function resolveConflict(job: Job, name: string): Promise<boolean> {
  const next = conflictChain.then(async () => {
    const b = job.batch;
    if (b.conflict !== 'ask') return b.conflict === 'replace';
    const more = b.pending > 1;
    const res = await openDialog<{ replace: boolean; all: boolean }>(done => <ConflictDialog name={name} more={more} done={done} />, { replace: false, all: false });
    if (res.all) b.conflict = res.replace ? 'replace' : 'skip';
    return res.replace;
  });
  conflictChain = next.catch(() => {});
  return next;
}

function ConflictDialog({ name, more, done }: { name: string; more: boolean; done: (v: { replace: boolean; all: boolean }) => void }) {
  const [all, setAll] = useState(false);
  return (
    <Dialog title="File already exists" onClose={() => done({ replace: false, all: false })}
      description={<>A file named <strong>{name}</strong> is already in this folder. Replacing it overwrites its contents.</>}
      footer={<>
        <Button variant="outline" data-autofocus onClick={() => done({ replace: false, all })}>Skip</Button>
        <Button variant="destructive" onClick={() => done({ replace: true, all })}>Replace</Button>
      </>}>
      {more && (
        <label class="check-row">
          <input type="checkbox" checked={all} onChange={ev => setAll(ev.currentTarget.checked)} />
          Do the same for other files in this upload
        </label>
      )}
    </Dialog>
  );
}

// ---- one file ----

async function run(uid: number, job: Job): Promise<void> {
  const { file } = job;
  const target = get(uid).target;
  const key = uploadKey(file, target);
  patch(uid, { status: 'uploading', error: undefined });
  try {
    await runInner(uid, job, target, key);
  } finally {
    const s = get(uid)?.status;
    if (s && !isBusy(s) && s !== 'error') job.batch.pending--;
  }
}

async function runInner(uid: number, job: Job, target: string, key: string): Promise<void> {
  const { file } = job;
  const parent = parentOf(target);
  if (parent !== job.batch.dir) await ensureDir(parent);
  let up: Upload | null = null;
  const saved = localGet(key);
  if (saved) {
    try { up = await api<Upload>('GET', '/api/uploads/' + saved); } catch { up = null; }
    if (up && (up.size !== file.size || up.path !== target)) up = null;
  }
  if (!up) {
    try {
      up = await api<Upload>('POST', '/api/uploads', { path: target, size: file.size, overwrite: job.overwrite, mtime: new Date(file.lastModified).toISOString() });
    } catch (err) {
      if (errCode(err) === 'exists' && !job.overwrite) {
        patch(uid, { status: 'conflict' });
        const replace = await resolveConflict(job, file.name);
        if (job.cancelled) return;
        if (replace) { job.overwrite = true; patch(uid, { status: 'uploading' }); return runInner(uid, job, target, key); }
        patch(uid, { status: 'skipped' });
        return;
      }
      throw err;
    }
    localSet(key, up.id);
  }
  job.id = up.id;
  const chunk = up.chunk_size || 32 * 1024 * 1024;
  let failures = 0;
  const started = Date.now(), startOffset = up.offset;
  let lastPaint = 0;
  patch(uid, { sent: up.offset });
  while (!up.done) {
    if (job.cancelled) return;
    if (up.offset === up.size) { up = await api<Upload>('POST', '/api/uploads/' + up.id + '/complete', {}); break; }
    const from = up.offset, end = Math.min(from + chunk, up.size);
    try {
      up = await putChunk(job, up, file.slice(from, end), loaded => {
        const now = Date.now();
        if (now - lastPaint < 150) return;
        lastPaint = now;
        const secs = (now - started) / 1000;
        const sent = from + loaded;
        patch(uid, { sent, rate: secs > 0.5 ? (sent - startOffset) / secs : 0, status: 'uploading' });
      });
      failures = 0;
      patch(uid, { sent: up.offset });
    } catch (err) {
      if (job.cancelled) return;
      if (err instanceof ApiError && err.body?.upload) { up = err.body.upload; if (err.code === 'offset_mismatch') continue; }
      if (err instanceof ApiError && err.status < 500 && err.status !== 408 && err.status !== 429) throw err;
      if (++failures > 8) throw new Error('Connection lost. Retry to continue where it stopped.');
      patch(uid, { status: 'retrying', rate: 0 });
      await sleep(Math.min(30000, 1000 * 2 ** failures));
      try { up = await api<Upload>('GET', '/api/uploads/' + up.id); } catch { /* try the chunk again */ }
    }
  }
  localSet(key, null);
  patch(uid, { status: 'done', sent: file.size, rate: 0 });
  refreshFor(target);
  loadUsage();
}

// XHR (not fetch) so there are upload progress events.
function putChunk(job: Job, up: Upload, blob: Blob, onProgress: (loaded: number) => void): Promise<Upload> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    job.xhr = xhr;
    xhr.open('PUT', '/api/uploads/' + up.id);
    xhr.setRequestHeader('X-LC-CSRF', '1');
    xhr.setRequestHeader('Upload-Offset', String(up.offset));
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.upload.onprogress = ev => onProgress(ev.loaded);
    xhr.onload = () => {
      let data: (Upload & ErrorBody) | null = null;
      try { data = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
      if (xhr.status >= 200 && xhr.status < 300 && data) return resolve(data);
      if (xhr.status === 401) unauthorized();
      const e = data?.error || {};
      reject(new ApiError(xhr.status, e.code || 'http_' + xhr.status, e.message || 'Upload failed', data));
    };
    xhr.onerror = () => reject(new Error('Network error'));
    xhr.onabort = () => reject(new Error('Aborted'));
    xhr.send(blob);
  });
}

// Tell the user about unfinished uploads from an earlier visit.
export async function notePendingUploads(): Promise<void> {
  try {
    const res = await api<{ uploads: Upload[] }>('GET', '/api/uploads');
    const n = res.uploads.filter(u => !u.done).length;
    if (n) toast(`${plural(n, 'unfinished upload')}. Upload the same file to the same folder again to continue.`, { duration: 8000 });
  } catch { /* not important */ }
}

window.addEventListener('beforeunload', ev => { if (isUploading()) { ev.preventDefault(); ev.returnValue = ''; } });

// ---- panel ----

export const panelOpen = signal(false);
const collapsed = signal(false);
const MAX_ROWS = 150;

function fmtEta(secs: number): string {
  if (!isFinite(secs) || secs <= 0) return '';
  if (secs < 10) return 'a few seconds left';
  if (secs < 60) return `${Math.round(secs / 5) * 5} s left`;
  if (secs < 3600) return `about ${Math.round(secs / 60)} min left`;
  const h = Math.floor(secs / 3600), m = Math.round((secs % 3600) / 60);
  return `about ${h} h${m ? ' ' + m + ' min' : ''} left`;
}

const folderLabel = (p: string) => p === '/' ? 'Files' : p.slice(p.lastIndexOf('/') + 1);

export function UploadsPanel() {
  const list = uploads.value;
  if (!panelOpen.value || !list.length) return null;
  const busy = active.value;
  const counted = list.filter(u => u.status !== 'cancelled' && u.status !== 'skipped');
  const total = counted.reduce((s, u) => s + u.size, 0);
  const sent = counted.reduce((s, u) => s + Math.min(u.sent, u.size), 0);
  const done = list.filter(u => u.status === 'done').length;
  const failed = list.filter(u => u.status === 'error').length;
  const rate = list.reduce((s, u) => s + (u.status === 'uploading' ? u.rate : 0), 0);
  const pct = total ? 100 * sent / total : busy.length ? 0 : 100;
  const isCollapsed = collapsed.value;

  let title: string, sub: string;
  if (busy.length) {
    title = `Uploading ${plural(busy.length, 'file')}`;
    sub = [`${fmtSize(sent)} of ${fmtSize(total)}`, rate ? fmtSize(rate) + '/s' : '', rate ? fmtEta((total - sent) / rate) : ''].filter(Boolean).join(' · ');
  } else if (failed) {
    title = `${plural(failed, 'upload')} failed`;
    sub = done ? `${plural(done, 'file')} uploaded` : 'Retry to continue where they stopped';
  } else {
    title = done ? `${plural(done, 'file')} uploaded` : 'Uploads finished';
    const other = list.length - done;
    sub = fmtSize(total) + (other ? ` · ${other} skipped or cancelled` : '');
  }

  // Busy and failed rows first (in the order they were added), finished ones after.
  const ordered = [...list.filter(u => isBusy(u.status) || u.status === 'error'), ...list.filter(u => !isBusy(u.status) && u.status !== 'error').reverse()];
  const rows = ordered.slice(0, MAX_ROWS);
  const state = busy.length ? 'busy' : failed ? 'failed' : 'done';

  return (
    <section class={'uploads ' + state + (isCollapsed ? ' collapsed' : '')} aria-label="Uploads">
      <div class="uploads-head">
        <ProgressRing pct={pct} state={state} />
        <button type="button" class="uploads-heading" onClick={() => { collapsed.value = !isCollapsed; }} aria-expanded={!isCollapsed}>
          <span class="title truncate">{title}</span>
          <span class="sub truncate" aria-live="polite">{sub}</span>
        </button>
        <Button variant="ghost" size="icon-sm" aria-label={isCollapsed ? 'Show uploads' : 'Hide upload list'} onClick={() => { collapsed.value = !isCollapsed; }}>
          {isCollapsed ? <ChevronUp /> : <ChevronDown />}
        </Button>
        {!busy.length && <Button variant="ghost" size="icon-sm" aria-label="Close" onClick={() => { panelOpen.value = false; clearFinished(); }}><X /></Button>}
      </div>
      <div class="uploads-bar" role="progressbar" aria-label="Total upload progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(pct)}>
        <div style={{ width: pct.toFixed(1) + '%' }} />
      </div>
      {!isCollapsed && (
        <>
          <div class="uploads-list">
            {rows.map(u => <UploadRow key={u.uid} u={u} />)}
            {ordered.length > rows.length && <div class="uploads-more">and {plural(ordered.length - rows.length, 'more file')}</div>}
          </div>
          <div class="uploads-foot">
            {busy.length > 0 && <Button variant="ghost" size="sm" onClick={cancelAll}>Cancel all</Button>}
            {failed > 0 && <Button variant="ghost" size="sm" onClick={retryFailed}><RotateCcw />Retry failed</Button>}
            <span class="spacer" />
            {list.length > busy.length + failed && <Button variant="ghost" size="sm" onClick={clearFinished}>Clear finished</Button>}
          </div>
        </>
      )}
    </section>
  );
}

function ProgressRing({ pct, state }: { pct: number; state: 'busy' | 'failed' | 'done' }) {
  if (state === 'done') return <span class="ring-icon ok"><CircleCheck /></span>;
  if (state === 'failed') return <span class="ring-icon bad"><CircleAlert /></span>;
  const r = 15, c = 2 * Math.PI * r;
  return (
    <span class="ring" aria-hidden="true">
      <svg viewBox="0 0 36 36">
        <circle class="ring-track" cx="18" cy="18" r={r} />
        <circle class="ring-fill" cx="18" cy="18" r={r} stroke-dasharray={c.toFixed(2)} stroke-dashoffset={(c * (1 - pct / 100)).toFixed(2)} />
      </svg>
      <span class="ring-pct">{Math.floor(pct)}</span>
    </span>
  );
}

function UploadRow({ u }: { u: UploadView }) {
  const pct = u.size ? Math.min(100, 100 * u.sent / u.size) : u.status === 'done' ? 100 : 0;
  const folder = parentOf(u.target);
  const into = <span class="upload-folder">{folderLabel(folder)}</span>;
  let meta;
  switch (u.status) {
    case 'queued': meta = <>Waiting · {fmtSize(u.size)} to {into}</>; break;
    case 'uploading': meta = <>{fmtSize(u.sent)} of {fmtSize(u.size)}{u.rate ? ' · ' + fmtSize(u.rate) + '/s' : ''}</>; break;
    case 'retrying': meta = <><LoaderCircle class="spin" size={12} />Connection problem, retrying…</>; break;
    case 'conflict': meta = <><CircleAlert size={12} />Already in {into}: replace or skip?</>; break;
    case 'done': meta = <><CircleCheck size={12} />{fmtSize(u.size)} to {into}</>; break;
    case 'cancelled': meta = 'Cancelled'; break;
    case 'skipped': meta = <>Skipped, already in {into}</>; break;
    case 'error': meta = <><CircleAlert size={12} />{u.error}</>; break;
  }
  const busy = isBusy(u.status);
  return (
    <div class={'upload ' + u.status}>
      <Thumb entry={{ name: u.name, type: 'file' }} />
      <div class="upload-body">
        <div class="upload-line">
          <span class="upload-name truncate" title={u.target}>{u.name}</span>
          {(u.status === 'uploading' || u.status === 'retrying') && <span class="upload-pct">{Math.floor(pct)}%</span>}
        </div>
        {(u.status === 'uploading' || u.status === 'retrying' || u.status === 'error') && <div class="progress"><div style={{ width: pct.toFixed(1) + '%' }} /></div>}
        <span class="upload-meta truncate">{meta}</span>
      </div>
      {busy && <Button variant="ghost" size="icon-sm" aria-label={'Cancel ' + u.name} title="Cancel" onClick={() => cancel(u.uid)}><X /></Button>}
      {u.status === 'error' && <Button variant="ghost" size="icon-sm" aria-label={'Retry ' + u.name} title="Retry" onClick={() => retry(u.uid)}><RotateCcw /></Button>}
      {u.status === 'done' && <Button variant="ghost" size="icon-sm" aria-label={'Show ' + u.name + ' in its folder'} title="Show in folder" onClick={() => navigate(folder)}><FolderOpen /></Button>}
      {(u.status === 'cancelled' || u.status === 'skipped' || u.status === 'error') && <Button variant="ghost" size="icon-sm" aria-label={'Remove ' + u.name} title="Remove from list" onClick={() => remove(u.uid)}><X /></Button>}
    </div>
  );
}
