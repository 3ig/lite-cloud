import { useEffect, useState } from 'preact/hooks';
import { RotateCcw, Trash2, X } from 'lucide-preact';
import { api, errCode, errMsg, joinPath, parentOf } from '../lib/api';
import { fmtDate, fmtRelative, fmtSize, plural } from '../lib/format';
import type { Entry, TrashItem } from '../lib/types';
import { Button } from '../ui/Button';
import { confirmDialog, promptDialog } from '../ui/dialog';
import { Empty, Skeleton, Thumb } from '../ui/misc';
import { toast } from '../ui/toast';
import { loadUsage, refreshTick } from './state';

export function TrashView() {
  const [data, setData] = useState<{ items: TrashItem[]; retention_days: number } | null>(null);
  const [error, setError] = useState('');
  const load = () => api<{ items: TrashItem[]; retention_days: number }>('GET', '/api/trash').then(d => { setData(d); setError(''); }, e => setError(errMsg(e)));
  useEffect(() => { load(); }, [refreshTick.value]);

  const restore = async (it: TrashItem) => {
    try {
      await api<Entry>('POST', '/api/trash/' + it.id + '/restore');
      toast.success(`Restored to ${it.path}`);
      load();
    } catch (err) {
      if (errCode(err) !== 'exists') { toast.error(errMsg(err)); return; }
      const name = await promptDialog({
        title: 'Restore under a new name', description: `Something is already at ${it.path}.`, label: 'New name',
        value: it.name.replace(/(\.[^.]+)?$/, ' (restored)$1'), confirm: 'Restore', selectStem: it.type === 'file',
      });
      if (!name) return;
      try {
        await api<Entry>('POST', '/api/trash/' + it.id + '/restore', { to: joinPath(parentOf(it.path), name) });
        toast.success(`Restored as "${name}"`);
        load();
      } catch (err2) { toast.error(errMsg(err2)); }
    }
  };

  const purge = async (it: TrashItem) => {
    if (!await confirmDialog({ title: `Delete "${it.name}" forever?`, description: 'This cannot be undone.', confirm: 'Delete forever', destructive: true })) return;
    try { await api('DELETE', '/api/trash/' + it.id); toast.success(`"${it.name}" deleted`); load(); loadUsage(); }
    catch (err) { toast.error(errMsg(err)); }
  };

  const empty = async () => {
    if (!data) return;
    if (!await confirmDialog({ title: 'Empty the trash?', description: `${plural(data.items.length, 'item')} will be deleted forever. This cannot be undone.`, confirm: 'Empty trash', destructive: true })) return;
    try { await api('DELETE', '/api/trash'); toast.success('Trash emptied'); load(); loadUsage(); }
    catch (err) { toast.error(errMsg(err)); }
  };

  return (
    <>
      <div class="page-head">
        <div class="grow">
          <h1 class="page-title">Trash</h1>
          <p class="page-sub">Deleted items stay here for {data?.retention_days ?? 30} days, then they're removed for good.</p>
        </div>
        {data && data.items.length > 0 && <Button variant="outline" onClick={empty}><Trash2 />Empty trash</Button>}
      </div>
      {error ? <p class="error-text">{error}</p>
        : data == null ? <div class="items">{[0, 1, 2].map(i => <div key={i} class="item"><Skeleton width="2.25rem" height="2.25rem" /><div class="grow stack-sm"><Skeleton width="35%" /><Skeleton width="50%" height="0.75rem" /></div></div>)}</div>
        : !data.items.length ? <Empty icon={Trash2} title="The trash is empty">Items you delete show up here, and can be restored for {data.retention_days} days.</Empty>
        : (
          <div class="items">
            {data.items.map(it => (
              <div key={it.id} class="item">
                <Thumb entry={{ name: it.name, type: it.type }} />
                <div class="item-body">
                  <span class="item-title truncate" title={it.name}>{it.name}</span>
                  <span class="item-meta">
                    <span class="sep truncate" title={it.path}>From {parentOf(it.path) === '/' ? 'Files' : parentOf(it.path)}</span>
                    <span class="sep">Deleted {fmtDate(it.deleted_at)}</span>
                    {it.type === 'file' && <span class="sep">{fmtSize(it.size)}</span>}
                    <span class="sep">Removed {fmtRelative(it.expires_at)}</span>
                  </span>
                </div>
                <div class="item-actions">
                  <Button variant="outline" size="sm" onClick={() => restore(it)}><RotateCcw />Restore</Button>
                  <Button variant="ghost-destructive" size="icon-sm" aria-label={`Delete ${it.name} forever`} title="Delete forever" onClick={() => purge(it)}><X /></Button>
                </div>
              </div>
            ))}
          </div>
        )}
    </>
  );
}
