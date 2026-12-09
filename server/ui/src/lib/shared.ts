// Files shared into the app from the system share sheet (Web Share Target).
//
// The service worker (sw.ts) stores them in a Cache named SHARE_CACHE: one entry
// per file at shareFileKey(i), and an index at SHARE_INDEX with their names. The
// app reads them back with takeSharedFiles() and empties the cache.

export const SHARE_CACHE = 'lc-share-target';
export const SHARE_INDEX = '/share-target/index';
export const shareFileKey = (i: number) => '/share-target/file/' + i;

export interface SharedIndex {
  at: number;
  files: { key: string; name: string; type: string; lastModified: number }[];
}

/** The files waiting from the last share, removed from the cache. Empty if there are none. */
export async function takeSharedFiles(): Promise<File[]> {
  if (!('caches' in window)) return [];
  const cache = await caches.open(SHARE_CACHE);
  const res = await cache.match(SHARE_INDEX);
  if (!res) return [];
  const index = await res.json() as SharedIndex;
  const files: File[] = [];
  for (const f of index.files) {
    const r = await cache.match(f.key);
    if (r) files.push(new File([await r.blob()], f.name, { type: f.type, lastModified: f.lastModified }));
  }
  await caches.delete(SHARE_CACHE);
  return files;
}
