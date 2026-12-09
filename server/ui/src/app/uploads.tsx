// Chunked, resumable uploads and the panel that shows them.
//
// Files go in chunks of the server's chunk_size (32 MiB). The upload id is kept in
// localStorage per file, so after a dropped connection or a reload, uploading the
// same file to the same folder continues where it stopped.
import { computed, signal } from '@preact/signals';
import { useState } from 'preact/hooks';
import { ChevronDown, ChevronUp, CircleAlert, CircleCheck, LoaderCircle, RotateCcw, X } from 'lucide-preact';
import { api, ApiError, errCode, errMsg, joinPath, parentOf, unauthorized } from '../lib/api';
import { fmtSize, plural } from '../lib/format';
import type { ErrorBody, Upload } from '../lib/types';
import { confirmDialog } from '../ui/dialog';
import { Button } from '../ui/Button';
import { Thumb } from '../ui/misc';
import { toast } from '../ui/toast';
import { currentDir, refresh, route } from './state';

type Status = 'queued' | 'uploading' | 'retrying' | 'done' | 'cancelled' | 'skipped' | 'error';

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

// Runtime data that doesn't belong in the rendered state.
interface Job { file: File; overwrite: boolean; id?: string; xhr?: XMLHttpRequest; cancelled: boolean }

export const uploads = signal<UploadView[]>([]);
const jobs = new Map<number, Job>();
const queue: number[] = [];
let running = false;
let nextUid = 1;

const active = computed(() => uploads.value.filter(u => u.status === 'queued' || u.status === 'uploading' || u.status === 'retrying'));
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

export function addUploads(files: File[], dir = currentDir()): void {
  if (!files.length) return;
  const added: UploadView[] = files.map(file => {
    const uid = nextUid++;
    jobs.set(uid, { file, overwrite: false, cancelled: false });
    queue.push(uid);
    return { uid, name: file.name, target: joinPath(dir, file.name), size: file.size, sent: 0, rate: 0, status: 'queued' };
  });
  uploads.value = [...uploads.value, ...added];
  panelOpen.value = true;
  pump();
}

async function pump(): Promise<void> {
  if (running) return;
  running = true;
  while (queue.length) {
    const uid = queue.shift()!;
    const job = jobs.get(uid);
    if (!job || job.cancelled) continue;
    try { await run(uid, job); }
    catch (err) {
      if (job.cancelled) continue;
      patch(uid, { status: 'error', error: errMsg(err) });
    }
  }
  running = false;
}

function cancel(uid: number): void {
  const job = jobs.get(uid);
  if (!job) return;
  job.cancelled = true;
  job.xhr?.abort();
  if (job.id) api('DELETE', '/api/uploads/' + job.id).catch(() => {});
  localSet(uploadKey(job.file, get(uid).target), null);
  patch(uid, { status: 'cancelled' });
}

function retry(uid: number): void {
  const job = jobs.get(uid);
  if (!job) return;
  job.cancelled = false;
  patch(uid, { status: 'queued', error: undefined });
  queue.push(uid);
  pump();
}

function remove(uid: number): void {
  jobs.delete(uid);
  uploads.value = uploads.value.filter(u => u.uid !== uid);
}

function clearFinished(): void {
  for (const u of uploads.value) if (!['queued', 'uploading', 'retrying'].includes(u.status)) jobs.delete(u.uid);
  uploads.value = active.value;
}

const sleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

async function run(uid: number, job: Job): Promise<void> {
  const { file } = job;
  const target = get(uid).target;
  const key = uploadKey(file, target);
  patch(uid, { status: 'uploading', error: undefined });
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
        const ok = await confirmDialog({ title: `Replace "${file.name}"?`, description: 'A file with this name already exists in this folder. Replacing it overwrites its contents.', confirm: 'Replace', destructive: true });
        if (ok) { job.overwrite = true; return run(uid, job); }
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
        if (now - lastPaint < 120) return;
        lastPaint = now;
        const secs = (now - started) / 1000;
        const sent = from + loaded;
        patch(uid, { sent, rate: secs > 1 ? (sent - startOffset) / secs : 0, status: 'uploading' });
      });
      failures = 0;
      patch(uid, { sent: up.offset });
    } catch (err) {
      if (job.cancelled) return;
      if (err instanceof ApiError && err.body?.upload) { up = err.body.upload; if (err.code === 'offset_mismatch') continue; }
      if (err instanceof ApiError && err.status < 500 && err.status !== 408 && err.status !== 429) throw err;
      if (++failures > 8) throw new Error('Connection lost. Retry to continue where it stopped.');
      patch(uid, { status: 'retrying' });
      await sleep(Math.min(30000, 1000 * 2 ** failures));
      try { up = await api<Upload>('GET', '/api/uploads/' + up.id); } catch { /* try the chunk again */ }
    }
  }
  localSet(key, null);
  patch(uid, { status: 'done', sent: file.size });
  const r = route.value;
  if (r.view === 'files' && parentOf(target) === r.path) refresh();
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

export function UploadsPanel() {
  const [collapsed, setCollapsed] = useState(false);
  const list = uploads.value;
  if (!panelOpen.value || !list.length) return null;
  const busy = active.value;
  const failed = list.filter(u => u.status === 'error').length;
  const total = list.reduce((s, u) => s + (u.status === 'cancelled' || u.status === 'skipped' ? 0 : u.size), 0);
  const sent = list.reduce((s, u) => s + (u.status === 'cancelled' || u.status === 'skipped' ? 0 : Math.min(u.sent, u.size)), 0);
  const title = busy.length ? `Uploading ${plural(busy.length, 'file')}…` : failed ? `${plural(failed, 'upload')} failed` : 'Uploads complete';
  return (
    <section class="uploads" aria-label="Uploads">
      <div class="uploads-head">
        <span class="title">{title}</span>
        {!busy.length && <Button variant="ghost" size="sm" onClick={clearFinished}>Clear</Button>}
        <Button variant="ghost" size="icon-sm" aria-label={collapsed ? 'Expand' : 'Collapse'} onClick={() => setCollapsed(!collapsed)}>
          {collapsed ? <ChevronUp /> : <ChevronDown />}
        </Button>
        {!busy.length && <Button variant="ghost" size="icon-sm" aria-label="Close" onClick={() => { panelOpen.value = false; clearFinished(); }}><X /></Button>}
      </div>
      {busy.length > 0 && <div class="uploads-summary"><div style={{ width: (total ? 100 * sent / total : 0).toFixed(1) + '%' }} /></div>}
      {!collapsed && (
        <div class="uploads-list">
          {list.map(u => <UploadRow key={u.uid} u={u} />)}
        </div>
      )}
    </section>
  );
}

function UploadRow({ u }: { u: UploadView }) {
  const pct = u.size ? Math.min(100, 100 * u.sent / u.size) : u.status === 'done' ? 100 : 0;
  let meta;
  switch (u.status) {
    case 'queued': meta = 'Waiting…'; break;
    case 'uploading': meta = `${fmtSize(u.sent)} of ${fmtSize(u.size)}${u.rate ? ' · ' + fmtSize(u.rate) + '/s' : ''}`; break;
    case 'retrying': meta = <><LoaderCircle class="spin" size={12} />Connection problem, retrying…</>; break;
    case 'done': meta = <><CircleCheck size={12} />{fmtSize(u.size)}</>; break;
    case 'cancelled': meta = 'Cancelled'; break;
    case 'skipped': meta = 'Skipped, the file exists'; break;
    case 'error': meta = <><CircleAlert size={12} />{u.error}</>; break;
  }
  const busy = u.status === 'queued' || u.status === 'uploading' || u.status === 'retrying';
  return (
    <div class={'upload ' + u.status}>
      <Thumb entry={{ name: u.name, type: 'file' }} />
      <div class="upload-body">
        <span class="upload-name truncate" title={u.target}>{u.name}</span>
        {(busy || u.status === 'error') && <div class="progress"><div style={{ width: pct.toFixed(1) + '%' }} /></div>}
        <span class="upload-meta truncate">{meta}</span>
      </div>
      {busy && <Button variant="ghost" size="icon-sm" aria-label={'Cancel ' + u.name} title="Cancel" onClick={() => cancel(u.uid)}><X /></Button>}
      {u.status === 'error' && <Button variant="ghost" size="icon-sm" aria-label={'Retry ' + u.name} title="Retry" onClick={() => retry(u.uid)}><RotateCcw /></Button>}
      {!busy && u.status !== 'error' && <Button variant="ghost" size="icon-sm" aria-label={'Remove ' + u.name} title="Remove from list" onClick={() => remove(u.uid)}><X /></Button>}
    </div>
  );
}
