// Entry point of the signed-in web UI (index.html).
import { render } from 'preact';
import { useEffect } from 'preact/hooks';
import { LoaderCircle } from 'lucide-preact';
import { api, ApiError, errMsg, setUnauthorizedHandler } from './lib/api';
import type { Me } from './lib/types';
import { Layers } from './ui/layers';
import { Toaster, toast } from './ui/toast';
import { ViewerHost } from './ui/viewer';
import { Login } from './app/Login';
import { Shell } from './app/Shell';
import { auth, loadUpdate, server, user } from './app/state';
import { notePendingUploads } from './app/uploads';
import { loadBrand, setBrand } from './lib/brand';
import { receiveSharedFiles, registerServiceWorker } from './app/shareTarget';

async function boot(): Promise<void> {
  try {
    const me = await api<Me>('GET', '/api/me');
    user.value = me.user;
    server.value = me.server;
    setBrand(me.server);
    auth.value = 'signed-in';
    notePendingUploads();
    loadUpdate();
    receiveSharedFiles();
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) { auth.value = 'signed-out'; loadBrand(); return; }
    auth.value = 'signed-out';
    toast.error('Could not reach the server: ' + errMsg(e));
  }
}

setUnauthorizedHandler(() => {
  if (auth.value === 'signed-in') toast('Your session ended. Please sign in again.');
  auth.value = 'signed-out';
});

function App() {
  useEffect(() => { boot(); }, []);
  return (
    <>
      {auth.value === 'checking' && <div class="center-page" aria-busy="true"><LoaderCircle class="spin muted" size={24} /></div>}
      {auth.value === 'signed-out' && <Login onSignedIn={boot} />}
      {auth.value === 'signed-in' && user.value && <Shell />}
      <ViewerHost />
      <Layers />
      <Toaster />
    </>
  );
}

registerServiceWorker();

render(<App />, document.getElementById('root')!);
