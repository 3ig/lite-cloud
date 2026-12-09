// A folder's entries as a table (desktop), compact rows (phone) or a grid of tiles.
import { ArrowDown, ArrowUp, EllipsisVertical } from 'lucide-preact';
import { parentOf, thumbUrl } from '../lib/api';
import { fmtDate, fmtDateTime, fmtSize } from '../lib/format';
import type { Entry } from '../lib/types';
import { Button } from '../ui/Button';
import { Skeleton, Thumb } from '../ui/misc';
import { deleteEntry, entryMenu, openEntry, renameEntry } from './actions';
import { sort, type SortKey } from './state';

type Props = { entries: Entry[]; layout: 'list' | 'grid'; showPath?: boolean; sortable?: boolean };

export function EntryList({ entries, layout, showPath, sortable }: Props) {
  const menu = (e: Entry, ev: MouseEvent) => {
    ev.preventDefault();
    ev.stopPropagation();
    const where = ev.type === 'contextmenu' ? { x: ev.clientX, y: ev.clientY } : { anchor: ev.currentTarget as HTMLElement };
    entryMenu(e, entries, where, { showInFolder: showPath });
  };
  const onKey = (e: Entry, ev: KeyboardEvent) => {
    if (ev.target !== ev.currentTarget) return;
    if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); openEntry(e, entries); }
    else if (ev.key === 'F2') { ev.preventDefault(); renameEntry(e); }
    else if (ev.key === 'Delete') { ev.preventDefault(); deleteEntry(e); }
    else if (ev.key === 'ContextMenu' || (ev.shiftKey && ev.key === 'F10')) {
      ev.preventDefault();
      const btn = (ev.currentTarget as HTMLElement).querySelector<HTMLElement>('.actions .btn');
      if (btn) entryMenu(e, entries, { anchor: btn }, { showInFolder: showPath });
    }
  };

  if (layout === 'grid') {
    return (
      <div class="grid" role="list">
        {entries.map(e => (
          <div key={e.path} class="tile" role="listitem" tabIndex={0} title={e.name} {...dropAttrs(e)}
            onClick={() => openEntry(e, entries)} onContextMenu={ev => menu(e, ev)} onKeyDown={ev => onKey(e, ev)}>
            <Thumb entry={e} src={e.thumb ? thumbUrl(e, 256) : null} />
            <div class="tile-body">
              <div class="grow">
                <div class="tile-name truncate">{e.name}</div>
                <div class="tile-meta truncate">{e.type === 'dir' ? fmtDate(e.mtime) : fmtSize(e.size)}</div>
              </div>
              <span class="actions">
                <Button variant="ghost" size="icon-sm" aria-label={'Actions for ' + e.name} aria-haspopup="menu" onClick={ev => menu(e, ev)}><EllipsisVertical /></Button>
              </span>
            </div>
          </div>
        ))}
      </div>
    );
  }

  return (
    <div class={'filelist' + (showPath ? ' with-path' : '')} role="table" aria-label="Files">
      <div class="filelist-head" role="row">
        <span role="columnheader">{sortable ? <SortButton k="name" label="Name" /> : 'Name'}</span>
        {showPath && <span role="columnheader">Folder</span>}
        <span role="columnheader" class="num">{sortable ? <SortButton k="size" label="Size" /> : 'Size'}</span>
        <span role="columnheader">{sortable ? <SortButton k="mtime" label="Modified" /> : 'Modified'}</span>
        <span role="columnheader"><span class="sr-only">Actions</span></span>
      </div>
      {entries.map(e => {
        const meta = (e.type === 'dir' ? '' : fmtSize(e.size) + ' · ') + fmtDate(e.mtime);
        return (
          <div key={e.path} class="entry" role="row" tabIndex={0} {...dropAttrs(e)}
            onClick={() => openEntry(e, entries)} onContextMenu={ev => menu(e, ev)} onKeyDown={ev => onKey(e, ev)}>
            <span class="entry-main" role="cell">
              <Thumb entry={e} src={e.thumb ? thumbUrl(e, 128) : null} />
              <span class="grow">
                <span class="entry-name truncate" title={e.name}>{e.name}</span>
                <span class="entry-meta truncate">{showPath ? (parentOf(e.path) === '/' ? 'Files' : parentOf(e.path)) + ' · ' : ''}{meta}</span>
              </span>
            </span>
            {showPath && <span class="cell truncate" role="cell" title={parentOf(e.path)}>{parentOf(e.path) === '/' ? 'Files' : parentOf(e.path)}</span>}
            <span class="cell num" role="cell">{e.type === 'dir' ? '—' : fmtSize(e.size)}</span>
            <span class="cell" role="cell" title={fmtDateTime(e.mtime)}>{fmtDate(e.mtime)}</span>
            <span class="actions" role="cell">
              <Button variant="ghost" size="icon-sm" aria-label={'Actions for ' + e.name} aria-haspopup="menu" onClick={ev => menu(e, ev)}><EllipsisVertical /></Button>
            </span>
          </div>
        );
      })}
    </div>
  );
}

// Folders accept dropped files, and open when a drag rests on them.
const dropAttrs = (e: Entry) => e.type === 'dir' ? { 'data-drop': e.path, 'data-spring': '' } : {};

function SortButton({ k, label }: { k: SortKey; label: string }) {
  const s = sort.value;
  const active = s.key === k;
  const toggle = () => { sort.value = active ? { key: k, desc: !s.desc } : { key: k, desc: k !== 'name' }; };
  return (
    <button type="button" class={'sort-btn' + (active ? ' active' : '')} onClick={toggle} aria-label={`Sort by ${label.toLowerCase()}`}>
      {label}{active && (s.desc ? <ArrowDown /> : <ArrowUp />)}
    </button>
  );
}

export function ListSkeleton({ layout, rows = 6 }: { layout: 'list' | 'grid'; rows?: number }) {
  if (layout === 'grid') {
    return <div class="grid" aria-busy="true">{Array.from({ length: rows }, (_, i) => <Skeleton key={i} height="10rem" class="tile-skel" />)}</div>;
  }
  return (
    <div class="filelist" aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} class="entry" style={{ cursor: 'default' }}>
          <span class="entry-main"><Skeleton width="2.25rem" height="2.25rem" /><Skeleton width={`${40 + ((i * 37) % 35)}%`} height="0.875rem" /></span>
          <span class="cell"><Skeleton width="3.5rem" height="0.75rem" /></span>
          <span class="cell"><Skeleton width="4.5rem" height="0.75rem" /></span>
          <span />
        </div>
      ))}
    </div>
  );
}

export function sortEntries(entries: Entry[], s: { key: SortKey; desc: boolean }, hidden: boolean): Entry[] {
  const es = hidden ? entries.slice() : entries.filter(e => !e.name.startsWith('.'));
  const byName = (a: Entry, b: Entry) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
  const cmp = s.key === 'mtime' ? (a: Entry, b: Entry) => Date.parse(a.mtime) - Date.parse(b.mtime) || byName(a, b)
    : s.key === 'size' ? (a: Entry, b: Entry) => a.size - b.size || byName(a, b)
    : byName;
  return es.sort((a, b) => ((a.type === 'dir') === (b.type === 'dir') ? 0 : a.type === 'dir' ? -1 : 1) || (s.desc ? -cmp(a, b) : cmp(a, b)));
}
