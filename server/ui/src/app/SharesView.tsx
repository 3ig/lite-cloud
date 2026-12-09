import { useEffect, useState } from 'preact/hooks';
import { Link2 } from 'lucide-preact';
import { api, errMsg } from '../lib/api';
import { plural } from '../lib/format';
import type { Share } from '../lib/types';
import { Empty, Skeleton } from '../ui/misc';
import { ShareItem } from './actions';
import { refreshTick } from './state';

export function SharesView() {
  const [shares, setShares] = useState<Share[] | null>(null);
  const [error, setError] = useState('');
  const load = () => api<{ shares: Share[] }>('GET', '/api/shares').then(r => { setShares(r.shares); setError(''); }, e => setError(errMsg(e)));
  useEffect(() => { load(); }, [refreshTick.value]);

  const active = shares?.filter(s => !s.expired) || [];
  const expired = shares?.filter(s => s.expired) || [];
  return (
    <>
      <div class="page-head">
        <div class="grow">
          <h1 class="page-title">Share links</h1>
          <p class="page-sub">Public links to files and folders. Anyone with a link can view and download, nothing else.</p>
        </div>
      </div>
      {error ? <p class="error-text">{error}</p>
        : shares == null ? <div class="items">{[0, 1, 2].map(i => <div key={i} class="item"><Skeleton width="2.25rem" height="2.25rem" /><div class="grow stack-sm"><Skeleton width="40%" /><Skeleton width="25%" height="0.75rem" /></div></div>)}</div>
        : !shares.length ? <Empty icon={Link2} title="No share links yet">Open the ⋮ menu on a file or folder and choose “Share link…”.</Empty>
        : (
          <div class="stack">
            {active.length > 0 && <div class="items">{active.map(sh => <ShareItem key={sh.token} sh={sh} onChange={load} />)}</div>}
            {expired.length > 0 && (
              <div class="stack-sm">
                <span class="label muted">{plural(expired.length, 'expired link')}</span>
                <div class="items">{expired.map(sh => <ShareItem key={sh.token} sh={sh} onChange={load} />)}</div>
              </div>
            )}
          </div>
        )}
    </>
  );
}
