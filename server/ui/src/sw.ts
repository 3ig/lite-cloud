// The service worker, served at /sw.js with scope "/".
//
// It does one job: receive files from the system share sheet (the manifest's
// share_target). It caches nothing else: API calls, files and the app itself
// always come from the server, which is the source of truth.
//
// A share arrives as a POST of multipart/form-data to /share-target. We keep the
// files in a Cache (see lib/shared.ts for the layout) and send the browser to
// /?share-target=1, where the app asks which folder to upload them into.
import { SHARE_CACHE, SHARE_INDEX, shareFileKey, type SharedIndex } from './lib/shared';

// Just enough of the ServiceWorkerGlobalScope types; the WebWorker lib can't be
// mixed with the DOM lib the rest of the UI is checked against.
interface ExtendableEvent extends Event { waitUntil(p: Promise<unknown>): void }
interface FetchEvent extends ExtendableEvent { request: Request; respondWith(r: Response | Promise<Response>): void }
interface SWScope {
  addEventListener(type: 'install' | 'activate', fn: (e: ExtendableEvent) => void): void;
  addEventListener(type: 'fetch', fn: (e: FetchEvent) => void): void;
  skipWaiting(): Promise<void>;
  clients: { claim(): Promise<void> };
}
const sw = self as unknown as SWScope;

sw.addEventListener('install', () => { sw.skipWaiting(); });
sw.addEventListener('activate', e => { e.waitUntil(sw.clients.claim()); });

sw.addEventListener('fetch', e => {
  const url = new URL(e.request.url);
  if (e.request.method === 'POST' && url.origin === location.origin && url.pathname === '/share-target') {
    e.respondWith(receiveShare(e.request));
  }
  // Everything else goes to the network as if there were no service worker.
});

async function receiveShare(req: Request): Promise<Response> {
  try {
    const form = await req.formData();
    const files = form.getAll('files').filter((f): f is File => f instanceof File && f.name !== '');
    const cache = await caches.open(SHARE_CACHE);
    // A new share replaces one that was never picked up.
    for (const k of await cache.keys()) await cache.delete(k);
    const index: SharedIndex = { at: Date.now(), files: [] };
    for (let i = 0; i < files.length; i++) {
      const f = files[i];
      const key = shareFileKey(i);
      await cache.put(key, new Response(f, { headers: { 'Content-Type': f.type || 'application/octet-stream' } }));
      index.files.push({ key, name: f.name, type: f.type, lastModified: f.lastModified });
    }
    await cache.put(SHARE_INDEX, new Response(JSON.stringify(index), { headers: { 'Content-Type': 'application/json' } }));
    return Response.redirect('/?share-target=1', 303);
  } catch {
    return Response.redirect('/?share-target=failed', 303);
  }
}
