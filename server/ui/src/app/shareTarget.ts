// Files shared into the app from the system share sheet: the service worker kept
// them and opened /?share-target=1. Ask where they go, then upload them.
import { errMsg } from '../lib/api';
import { plural } from '../lib/format';
import { takeSharedFiles } from '../lib/shared';
import { toast } from '../ui/toast';
import { pickFolder } from './actions';
import { addUploads } from './uploads';
import { currentDir, navigate } from './state';

let busy = false;

/** Call once signed in. Does nothing unless the page was opened by a share. */
export async function receiveSharedFiles(): Promise<void> {
  const params = new URLSearchParams(location.search);
  const flag = params.get('share-target');
  if (flag == null || busy) return;
  busy = true;
  // Drop the flag from the address so a reload doesn't ask again.
  params.delete('share-target');
  const qs = params.toString();
  history.replaceState(history.state, '', location.pathname + (qs ? '?' + qs : '') + location.hash);
  try {
    if (flag === 'failed') { toast.error('The shared files could not be received. Try sharing them again.'); return; }
    let files: File[];
    try { files = await takeSharedFiles(); }
    catch (e) { toast.error('Could not read the shared files: ' + errMsg(e)); return; }
    if (!files.length) return;
    const what = files.length === 1 ? `"${files[0].name}"` : plural(files.length, 'file');
    const dir = await pickFolder(`Upload ${what}`, currentDir(), null, { description: 'Choose the folder to upload to.', confirm: 'Upload here' });
    if (dir == null) { toast('Upload cancelled'); return; }
    navigate(dir);
    addUploads(files, dir);
  } finally { busy = false; }
}

/** Register the service worker (sw.js), which receives shared files. */
export function registerServiceWorker(): void {
  if (!('serviceWorker' in navigator)) return;
  navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch(() => { /* the app works without it */ });
}
