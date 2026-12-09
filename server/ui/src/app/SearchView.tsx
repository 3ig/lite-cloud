// Search by name under the current folder. Results stream in (NDJSON) as the
// server finds them; a new query cancels the old one.
import { useEffect, useState } from 'preact/hooks';
import { LoaderCircle, SearchX } from 'lucide-preact';
import { isAbort, q } from '../lib/api';
import { plural } from '../lib/format';
import type { Entry, ErrorBody, SearchLine } from '../lib/types';
import { Empty } from '../ui/misc';
import { EntryList, ListSkeleton } from './EntryList';
import { layout, refreshTick } from './state';

export function SearchView({ dir, text }: { dir: string; text: string }) {
  const [results, setResults] = useState<Entry[]>([]);
  const [status, setStatus] = useState<{ done: boolean; truncated?: boolean; error?: string }>({ done: false });

  useEffect(() => {
    const ctl = new AbortController();
    setResults([]);
    setStatus({ done: false });
    (async () => {
      const r = await fetch('/api/fs/search?path=' + q(dir) + '&q=' + q(text) + '&limit=1000', { signal: ctl.signal, credentials: 'same-origin' });
      if (!r.ok || !r.body) { const d: ErrorBody = await r.json().catch(() => ({})); throw new Error(d.error?.message || r.statusText); }
      const reader = r.body.getReader();
      const dec = new TextDecoder();
      let buf = '';
      let batch: Entry[] = [];
      let last = 0;
      const flush = () => { if (batch.length) { const b = batch; batch = []; setResults(prev => [...prev, ...b]); } };
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let nl;
        while ((nl = buf.indexOf('\n')) >= 0) {
          const line = buf.slice(0, nl); buf = buf.slice(nl + 1);
          if (!line) continue;
          const msg = JSON.parse(line) as SearchLine;
          if (msg.entry) batch.push(msg.entry);
          else if (msg.done) { flush(); setStatus({ done: true, truncated: msg.truncated, error: msg.error }); }
        }
        // Render in batches so a big result set doesn't re-render per line.
        if (Date.now() - last > 100) { flush(); last = Date.now(); }
      }
      flush();
      setStatus(s => s.done ? s : { done: true });
    })().catch(err => { if (!isAbort(err)) setStatus({ done: true, error: (err as Error).message }); });
    return () => ctl.abort();
  }, [dir, text, refreshTick.value]);

  const where = dir === '/' ? 'all files' : dir;
  return (
    <>
      <div class="toolbar">
        <span class="count row-flex">
          {!status.done && <LoaderCircle class="spin" size={14} />}
          {status.done
            ? <>{plural(results.length, 'result')} for “{text}” in {where}{status.truncated ? ' (showing the first 1000)' : ''}</>
            : <>Searching {where}…{results.length ? ` ${plural(results.length, 'result')} so far` : ''}</>}
        </span>
      </div>
      {status.error && <p class="error-text" style={{ marginBottom: '1rem' }}>Search stopped: {status.error}</p>}
      {results.length > 0 ? <EntryList entries={results} layout={layout.value} showPath />
        : !status.done ? <ListSkeleton layout={layout.value} rows={3} />
        : <Empty icon={SearchX} title="No matches">Nothing in {where} has a name containing “{text}”. Search looks at names only, not file contents.</Empty>}
    </>
  );
}
