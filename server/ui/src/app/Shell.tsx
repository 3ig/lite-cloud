// The signed-in layout: sidebar, header with breadcrumbs and search, the page, uploads.
import type { ComponentType } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import {
  ChevronRight, Cloud, CloudUpload, Folder, HardDrive, Link2, LogOut, Menu, Monitor, Moon, Search, Settings, Sun, Trash2, X,
} from 'lucide-preact';
import { api, errMsg } from '../lib/api';
import { brandName } from '../lib/brand';
import { fmtSize } from '../lib/format';
import { dragHasFiles, fromDrop } from '../lib/picked';
import { toast } from '../ui/toast';
import { Button } from '../ui/Button';
import { openMenu } from '../ui/menu';
import { FilesView } from './FilesView';
import { SearchView } from './SearchView';
import { SettingsView } from './SettingsView';
import { SharesView } from './SharesView';
import { TrashView } from './TrashView';
import { auth, currentDir, hashFor, navigate, navOpen, route, search, refreshTick, theme, update, usage, loadUsage, user, type Route } from './state';
import { addUploads, uploads, panelOpen, UploadsPanel } from './uploads';

export function Shell() {
  const r = route.value;
  const searching = search.value.trim() !== '';

  useEffect(() => {
    const title = r.view === 'files' ? (r.path === '/' ? 'Files' : r.path.slice(r.path.lastIndexOf('/') + 1))
      : r.view === 'shares' ? 'Share links' : r.view === 'trash' ? 'Trash' : 'Settings';
    document.title = (searching ? `Search: ${search.value} · ` : '') + title + ' · ' + brandName.value;
  }, [r, searching, search.value, brandName.value]);

  useEffect(() => {
    if (!navOpen.value) return;
    const onKey = (ev: KeyboardEvent) => { if (ev.key === 'Escape') navOpen.value = false; };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [navOpen.value]);

  useEffect(() => {
    document.body.classList.toggle('has-uploads', panelOpen.value && uploads.value.length > 0);
  }, [panelOpen.value, uploads.value.length]);

  return (
    <div class="shell">
      <Sidebar />
      {navOpen.value && <div class="backdrop nav-backdrop" onClick={() => { navOpen.value = false; }} />}
      <div class="content">
        <Header />
        <main class="main" id="main" data-drop={r.view === 'files' ? r.path : undefined}>
          {r.view === 'files' && (searching ? <SearchView dir={r.path} text={search.value.trim()} /> : <FilesView path={r.path} />)}
          {r.view === 'shares' && <SharesView />}
          {r.view === 'trash' && <TrashView />}
          {r.view === 'settings' && <SettingsView />}
        </main>
      </div>
      <UploadsPanel />
      <DropZone />
    </div>
  );
}

type NavItem = { href: string; label: string; icon: ComponentType; active: (r: Route) => boolean };
const navItems: NavItem[] = [
  { href: '#/', label: 'Files', icon: Folder, active: r => r.view === 'files' },
  { href: '#!shares', label: 'Share links', icon: Link2, active: r => r.view === 'shares' },
  { href: '#!trash', label: 'Trash', icon: Trash2, active: r => r.view === 'trash' },
  { href: '#!settings', label: 'Settings', icon: Settings, active: r => r.view === 'settings' },
];

const themeIcon = { light: Sun, dark: Moon, system: Monitor };

export function themeMenu(anchor: HTMLElement) {
  openMenu({ anchor, align: 'start' }, [
    { label: 'Light', icon: Sun, checked: theme.value === 'light', onSelect: () => { theme.value = 'light'; } },
    { label: 'Dark', icon: Moon, checked: theme.value === 'dark', onSelect: () => { theme.value = 'dark'; } },
    { label: 'System', icon: Monitor, checked: theme.value === 'system', onSelect: () => { theme.value = 'system'; } },
  ], 'Theme');
}

async function signOut() {
  try { await api('POST', '/api/auth/logout'); } catch { /* signed out anyway */ }
  user.value = null;
  auth.value = 'signed-out';
}

// How full the disk is: "120 GB used", "380 GB free", and a bar. Refreshed on
// navigation, after uploads and deletes (they call loadUsage) and every 5 min.
function StorageMeter() {
  const r = route.value, tick = refreshTick.value;
  useEffect(() => { loadUsage(); }, [r, tick]);
  useEffect(() => {
    const t = window.setInterval(loadUsage, 5 * 60 * 1000);
    return () => window.clearInterval(t);
  }, []);
  const u = usage.value;
  if (!u || !u.total) return null;
  const pct = Math.min(100, Math.round((u.used / u.total) * 100));
  const low = u.free < u.total * 0.1;
  return (
    <div class={'storage' + (low ? ' storage-low' : '')} title={`${fmtSize(u.used)} used, ${fmtSize(u.free)} free of ${fmtSize(u.total)}`}>
      <div class="storage-head">
        <HardDrive />
        <span class="grow">Storage</span>
        <span class="storage-pct">{pct}%</span>
      </div>
      <div class="storage-bar" role="meter" aria-label="Disk space used" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-valuetext={`${pct}% used`}>
        <span style={{ width: pct + '%' }} />
      </div>
      <div class="storage-text">
        <span><b>{fmtSize(u.used)}</b> used</span>
        <span><b>{fmtSize(u.free)}</b> free</span>
      </div>
    </div>
  );
}

function Sidebar() {
  const r = route.value;
  const u = user.value!;
  const ThemeIcon = themeIcon[theme.value];
  return (
    <aside class={'sidebar' + (navOpen.value ? ' open' : '')} aria-label="Navigation">
      <div class="sidebar-head">
        <span class="brand-mark"><Cloud /></span>
        <div class="grow">
          <div class="brand-name truncate" title={brandName.value}>{brandName.value}</div>
        </div>
        <Button variant="ghost" size="icon-sm" class="menu-close" aria-label="Close menu" onClick={() => { navOpen.value = false; }}><X /></Button>
      </div>
      <nav class="nav">
        {navItems.map(it => {
          const I = it.icon;
          const dot = it.href === '#!settings' && update.value?.available;
          return (
            <a key={it.href} href={it.href} class="nav-item" data-drop={it.href === '#/' ? '/' : undefined} aria-current={it.active(r) ? 'page' : undefined}>
              <I />{it.label}
              {dot && <span class="nav-dot" title={`Version ${update.value!.latest} is available`}><span class="sr-only">(update available)</span></span>}
            </a>
          );
        })}
      </nav>
      <div class="sidebar-foot">
        <StorageMeter />
        <div class="user-chip">
          <span class="avatar" aria-hidden="true">{u.username.slice(0, 2)}</span>
          <div class="grow">
            <div class="truncate" style={{ fontWeight: 500 }}>{u.username}</div>
            <div class="brand-sub">Signed in</div>
          </div>
          <Button variant="ghost" size="icon-sm" aria-label="Theme" title="Theme" aria-haspopup="menu" onClick={ev => themeMenu(ev.currentTarget as HTMLElement)}><ThemeIcon /></Button>
          <Button variant="ghost" size="icon-sm" aria-label="Sign out" title="Sign out" onClick={signOut}><LogOut /></Button>
        </div>
      </div>
    </aside>
  );
}

function Header() {
  const r = route.value;
  const [text, setText] = useState(search.value);
  const [mobileOpen, setMobileOpen] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  // Route changes clear the search (state.ts); keep the box in step.
  useEffect(() => { if (search.value === '') { setText(''); setMobileOpen(false); } }, [search.value]);

  // "/" focuses search, like many web apps.
  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      const t = ev.target as HTMLElement;
      if (ev.key === '/' && !ev.metaKey && !ev.ctrlKey && !['INPUT', 'TEXTAREA', 'SELECT'].includes(t.tagName) && !document.querySelector('.dialog, .menu, .viewer')) {
        ev.preventDefault();
        setMobileOpen(true);
        requestAnimationFrame(() => input.current?.focus());
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  const onInput = (v: string) => {
    setText(v);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => { search.value = v; }, 300);
  };
  const clear = () => { clearTimeout(timer.current); setText(''); search.value = ''; setMobileOpen(false); };

  return (
    <header class={'header' + (mobileOpen ? ' searching' : '')}>
      <Button variant="ghost" size="icon" class="menu-btn" aria-label="Open menu" onClick={() => { navOpen.value = true; }}><Menu /></Button>
      <Crumbs r={r} />
      {r.view === 'files' && (
        <>
          <div class={'header-search input-icon' + (mobileOpen ? '' : ' collapsed')} role="search">
            <Search />
            <input ref={input} class="input" type="search" value={text} placeholder={currentDir() === '/' ? 'Search files' : 'Search this folder'}
              aria-label="Search by name" autocomplete="off" spellcheck={false}
              onInput={ev => onInput(ev.currentTarget.value)}
              onKeyDown={ev => {
                if (ev.key === 'Escape') { ev.preventDefault(); clear(); input.current?.blur(); }
                if (ev.key === 'Enter') { clearTimeout(timer.current); search.value = text; }
              }} />
            {text ? <Button variant="ghost" size="icon-sm" class="input-clear" aria-label="Clear search" onClick={clear}><X /></Button>
              : <span class="kbd desktop-only">/</span>}
          </div>
          {!mobileOpen && <Button variant="ghost" size="icon" class="search-toggle" aria-label="Search" onClick={() => { setMobileOpen(true); requestAnimationFrame(() => input.current?.focus()); }}><Search /></Button>}
          {mobileOpen && <Button variant="ghost" size="sm" class="search-toggle" onClick={clear}>Cancel</Button>}
        </>
      )}
    </header>
  );
}

function Crumbs({ r }: { r: Route }) {
  const ref = useRef<HTMLElement>(null);
  useEffect(() => { if (ref.current) ref.current.scrollLeft = ref.current.scrollWidth; });
  if (r.view !== 'files') {
    const label = r.view === 'shares' ? 'Share links' : r.view === 'trash' ? 'Trash' : 'Settings';
    return <nav class="crumbs" aria-label="Location"><span class="crumb" aria-current="page">{label}</span></nav>;
  }
  const parts = r.path.split('/').filter(Boolean);
  const isSearch = search.value.trim() !== '';
  return (
    <nav ref={ref} class="crumbs" aria-label="Breadcrumb">
      {parts.length || isSearch ? <a class="crumb" href="#/" data-drop="/"><HardDrive />Files</a> : <span class="crumb" data-drop="/" aria-current="page"><HardDrive />Files</span>}
      {parts.map((p, i) => {
        const path = '/' + parts.slice(0, i + 1).join('/');
        const last = i === parts.length - 1 && !isSearch;
        return (
          <span key={path} class="row-flex" style={{ gap: '0.125rem' }}>
            <ChevronRight class="crumb-sep" />
            {last ? <span class="crumb" data-drop={path} aria-current="page">{p}</span> : <a class="crumb" href={hashFor(path)} data-drop={path}>{p}</a>}
          </span>
        );
      })}
      {isSearch && <><ChevronRight class="crumb-sep" /><span class="crumb" aria-current="page">Search</span></>}
    </nav>
  );
}

// Drag files or folders from the desktop onto the page. The drop goes into the
// element under the pointer with a data-drop folder path: a folder row or tile, a
// breadcrumb, the "Files" nav item, or else the open folder (the <main> element).
// Holding a drag over a folder for a moment opens it, so files can be dropped
// deeper without letting go.
function DropZone() {
  const [target, setTarget] = useState<string | null | undefined>(undefined); // undefined = no drag
  useEffect(() => {
    let lit: HTMLElement | null = null;
    let springTimer = 0, idleTimer = 0;
    const light = (el: HTMLElement | null) => {
      if (el === lit) return;
      lit?.classList.remove('drop-target');
      lit = el;
      clearTimeout(springTimer);
      if (!el) return;
      el.classList.add('drop-target');
      const dir = el.dataset.drop!;
      if (el.dataset.spring != null) springTimer = window.setTimeout(() => { if (lit === el) navigate(dir); }, 1000);
    };
    const reset = () => {
      light(null);
      clearTimeout(idleTimer);
      document.body.classList.remove('dragging-files');
      setTarget(undefined);
    };
    const find = (ev: DragEvent) => (ev.target instanceof Element ? ev.target.closest<HTMLElement>('[data-drop]') : null);
    const over = (ev: DragEvent) => {
      if (!dragHasFiles(ev) || auth.value !== 'signed-in') return;
      ev.preventDefault();
      const el = find(ev);
      light(el);
      ev.dataTransfer!.dropEffect = el ? 'copy' : 'none';
      document.body.classList.add('dragging-files');
      setTarget(el ? el.dataset.drop! : null);
      // dragover repeats while the pointer is over the page; when it stops, the drag left.
      clearTimeout(idleTimer);
      idleTimer = window.setTimeout(reset, 250);
    };
    const leave = (ev: DragEvent) => { if (!ev.relatedTarget) reset(); };
    const drop = (ev: DragEvent) => {
      if (!dragHasFiles(ev)) return;
      ev.preventDefault();
      const dir = find(ev)?.dataset.drop;
      const dt = ev.dataTransfer!;
      reset();
      if (dir == null || auth.value !== 'signed-in') return;
      fromDrop(dt).then(p => {
        if (!p.files.length && !p.dirs.length) { toast('Nothing to upload: the drop had no files.'); return; }
        addUploads(p, dir);
      }, err => toast.error('Could not read the dropped files: ' + errMsg(err)));
    };
    document.addEventListener('dragover', over);
    document.addEventListener('dragleave', leave);
    document.addEventListener('drop', drop);
    document.addEventListener('dragend', reset);
    return () => {
      reset();
      document.removeEventListener('dragover', over);
      document.removeEventListener('dragleave', leave);
      document.removeEventListener('drop', drop);
      document.removeEventListener('dragend', reset);
    };
  }, []);
  if (target === undefined) return null;
  return (
    <div class={'drop-hint' + (target == null ? ' none' : '')} aria-hidden="true">
      <CloudUpload />
      {target == null
        ? <span>Drop onto a folder to upload</span>
        : <span>Drop to upload to <strong>{target === '/' ? 'Files' : target.slice(target.lastIndexOf('/') + 1)}</strong></span>}
    </div>
  );
}
