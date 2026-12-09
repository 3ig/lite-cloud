// The folder view: toolbar plus the folder's contents.
import { useEffect, useRef, useState } from 'preact/hooks';
import {
  ArrowDownWideNarrow, ChevronDown, CloudUpload, Eye, EyeOff, FilePlus, FolderPlus, FolderSearch, FolderUp, LayoutGrid, List, RotateCcw, Upload,
} from 'lucide-preact';
import { api, ApiError, errMsg, q } from '../lib/api';
import { plural } from '../lib/format';
import { fromInput } from '../lib/picked';
import type { Entry, ListResponse } from '../lib/types';
import { Button } from '../ui/Button';
import { openMenu } from '../ui/menu';
import { Empty, Segmented } from '../ui/misc';
import { newFolder } from './actions';
import { EntryList, ListSkeleton, sortEntries } from './EntryList';
import { layout, navigate, refreshTick, showHidden, sort, type SortKey } from './state';
import { addUploads } from './uploads';

const sortLabels: Record<SortKey, string> = { name: 'Name', mtime: 'Modified', size: 'Size' };

export function FilesView({ path }: { path: string }) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState<{ msg: string; code: string } | null>(null);
  const [loadedPath, setLoadedPath] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const folderInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const ctl = new AbortController();
    // Keep showing the old listing while refreshing the same folder; show a skeleton for a new one.
    if (loadedPath !== path) setEntries(null);
    setError(null);
    api<ListResponse>('GET', '/api/fs/list?path=' + q(path), undefined, ctl.signal)
      .then(res => { setEntries(res.entries); setLoadedPath(path); })
      .catch(err => {
        if (ctl.signal.aborted || (err instanceof ApiError && err.status === 401)) return;
        setError({ msg: errMsg(err), code: err instanceof ApiError ? err.code : '' });
      });
    return () => ctl.abort();
  }, [path, refreshTick.value]);

  const shown = entries ? sortEntries(entries, sort.value, showHidden.value) : null;
  const hiddenCount = entries ? entries.length - entries.filter(e => !e.name.startsWith('.')).length : 0;

  const sortMenu = (ev: MouseEvent) => openMenu({ anchor: ev.currentTarget as HTMLElement }, [
    ...(['name', 'mtime', 'size'] as SortKey[]).map(k => ({
      label: sortLabels[k], checked: sort.value.key === k,
      onSelect: () => { sort.value = { key: k, desc: k === 'name' ? false : true }; },
    })),
    'separator',
    { label: 'Ascending', checked: !sort.value.desc, onSelect: () => { sort.value = { ...sort.value, desc: false }; } },
    { label: 'Descending', checked: sort.value.desc, onSelect: () => { sort.value = { ...sort.value, desc: true }; } },
    'separator',
    { label: showHidden.value ? 'Hide hidden files' : 'Show hidden files', icon: showHidden.value ? EyeOff : Eye, onSelect: () => { showHidden.value = !showHidden.value; } },
  ], 'Sort by');

  const pickFiles = () => fileInput.current?.click();
  const uploadMenu = (ev: MouseEvent) => openMenu({ anchor: ev.currentTarget as HTMLElement, align: 'start' }, [
    { label: 'Upload files', icon: FilePlus, onSelect: pickFiles },
    { label: 'Upload a folder', icon: FolderUp, onSelect: () => folderInput.current?.click() },
  ]);
  const onPicked = (ev: Event) => {
    const input = ev.currentTarget as HTMLInputElement;
    addUploads(fromInput(input.files), path);
    input.value = '';
  };

  return (
    <>
      <div class="toolbar">
        <span class="split-btn">
          <Button onClick={pickFiles}><Upload />Upload</Button>
          <Button aria-label="More upload options" aria-haspopup="menu" title="Upload files or a folder" onClick={uploadMenu}><ChevronDown /></Button>
        </span>
        <Button variant="outline" onClick={() => newFolder(path)} aria-label="New folder" title="New folder"><FolderPlus /><span class="label-sm-hide">New folder</span></Button>
        <span class="spacer" />
        {shown && <span class="count">{plural(shown.length, 'item')}{!showHidden.value && hiddenCount ? ` · ${hiddenCount} hidden` : ''}</span>}
        <Button variant="outline" size="sm" aria-haspopup="menu" onClick={sortMenu} aria-label="Sort and view options">
          <ArrowDownWideNarrow /><span class="label-sm-hide">{sortLabels[sort.value.key]}</span>
        </Button>
        <Segmented iconOnly label="Layout" value={layout.value} onChange={v => { layout.value = v; }}
          options={[{ value: 'list', label: 'List view', icon: List }, { value: 'grid', label: 'Grid view', icon: LayoutGrid }]} />
        <input ref={fileInput} type="file" multiple hidden onChange={onPicked} />
        <input ref={folderInput} type="file" multiple hidden {...{ webkitdirectory: true }} onChange={onPicked} />
      </div>

      {error ? (
        <Empty icon={FolderSearch} title={error.code === 'not_found' ? 'Folder not found' : 'Could not open this folder'}
          action={<div class="row-flex">
            <Button variant="outline" onClick={() => navigate('/')}>Go to Files</Button>
            <Button variant="outline" onClick={() => { refreshTick.value++; }}><RotateCcw />Try again</Button>
          </div>}>
          {error.code === 'not_found' ? `${path} doesn't exist. It may have been moved or deleted.` : error.msg}
        </Empty>
      ) : shown == null ? (
        <ListSkeleton layout={layout.value} />
      ) : shown.length === 0 ? (
        entries!.length ? (
          <Empty icon={EyeOff} title="Only hidden files here"
            action={<Button variant="outline" onClick={() => { showHidden.value = true; }}><Eye />Show hidden files</Button>}>
            {`${plural(entries!.length, 'hidden item')} (names starting with a dot).`}
          </Empty>
        ) : (
          <div class="drop-empty">
            <span class="drop-empty-icon"><CloudUpload /></span>
            <div class="empty-title">Drop files or folders here</div>
            <p class="empty-text">This folder is empty. Drag files from your computer, or choose them.</p>
            <div class="row-flex">
              <Button variant="outline" onClick={pickFiles}><FilePlus />Choose files</Button>
              <Button variant="outline" onClick={() => folderInput.current?.click()}><FolderUp />Choose a folder</Button>
            </div>
          </div>
        )
      ) : (
        <EntryList entries={shown} layout={layout.value} sortable />
      )}
    </>
  );
}
