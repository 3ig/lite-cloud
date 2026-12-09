// The signed-in layout: sidebar, header with breadcrumbs and search, the page, uploads.
import type { ComponentType } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import {
  ChevronRight, Cloud, CloudUpload, Folder, HardDrive, Link2, LogOut, Menu, Monitor, Moon, Search, Settings, Sun, Trash2, X,
} from 'lucide-preact';
import { api } from '../lib/api';
import { Button } from '../ui/Button';
import { openMenu } from '../ui/menu';
import { FilesView } from './FilesView';
import { SearchView } from './SearchView';
import { SettingsView } from './SettingsView';
import { SharesView } from './SharesView';
import { TrashView } from './TrashView';
import { auth, currentDir, hashFor, navOpen, route, search, theme, user, type Route } from './state';
import { addUploads, uploads, panelOpen, UploadsPanel } from './uploads';

export function Shell() {
  const r = route.value;
  const searching = search.value.trim() !== '';

  useEffect(() => {
    const title = r.view === 'files' ? (r.path === '/' ? 'Files' : r.path.slice(r.path.lastIndexOf('/') + 1))
      : r.view === 'shares' ? 'Share links' : r.view === 'trash' ? 'Trash' : 'Settings';
    document.title = (searching ? `Search: ${search.value} · ` : '') + title + ' · lite-cloud';
  }, [r, searching, search.value]);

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
        <main class="main" id="main">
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

function Sidebar() {
  const r = route.value;
  const u = user.value!;
  const ThemeIcon = themeIcon[theme.value];
  return (
    <aside class={'sidebar' + (navOpen.value ? ' open' : '')} aria-label="Navigation">
      <div class="sidebar-head">
        <span class="brand-mark"><Cloud /></span>
        <div class="grow">
          <div class="brand-name">lite-cloud</div>
        </div>
        <Button variant="ghost" size="icon-sm" class="menu-close" aria-label="Close menu" onClick={() => { navOpen.value = false; }}><X /></Button>
      </div>
      <nav class="nav">
        {navItems.map(it => {
          const I = it.icon;
          return <a key={it.href} href={it.href} class="nav-item" aria-current={it.active(r) ? 'page' : undefined}><I />{it.label}</a>;
        })}
      </nav>
      <div class="sidebar-foot">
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
      {parts.length || isSearch ? <a class="crumb" href="#/"><HardDrive />Files</a> : <span class="crumb" aria-current="page"><HardDrive />Files</span>}
      {parts.map((p, i) => {
        const path = '/' + parts.slice(0, i + 1).join('/');
        const last = i === parts.length - 1 && !isSearch;
        return (
          <span key={path} class="row-flex" style={{ gap: '0.125rem' }}>
            <ChevronRight class="crumb-sep" />
            {last ? <span class="crumb" aria-current="page">{p}</span> : <a class="crumb" href={hashFor(path)}>{p}</a>}
          </span>
        );
      })}
      {isSearch && <><ChevronRight class="crumb-sep" /><span class="crumb" aria-current="page">Search</span></>}
    </nav>
  );
}

// Drag files from the desktop anywhere onto the folder view.
function DropZone() {
  const [over, setOver] = useState(false);
  useEffect(() => {
    let depth = 0;
    const hasFiles = (ev: DragEvent) => !!ev.dataTransfer?.types.includes('Files');
    const enter = (ev: DragEvent) => { if (hasFiles(ev) && route.value.view === 'files') { depth++; setOver(true); } };
    const leave = () => { if (--depth <= 0) { depth = 0; setOver(false); } };
    const overFn = (ev: DragEvent) => { if (hasFiles(ev)) ev.preventDefault(); };
    const drop = (ev: DragEvent) => {
      if (!ev.dataTransfer?.files.length) return;
      ev.preventDefault();
      depth = 0; setOver(false);
      if (route.value.view === 'files') addUploads([...ev.dataTransfer.files], currentDir());
    };
    document.addEventListener('dragenter', enter);
    document.addEventListener('dragleave', leave);
    document.addEventListener('dragover', overFn);
    document.addEventListener('drop', drop);
    return () => {
      document.removeEventListener('dragenter', enter);
      document.removeEventListener('dragleave', leave);
      document.removeEventListener('dragover', overFn);
      document.removeEventListener('drop', drop);
    };
  }, []);
  if (!over) return null;
  const dir = currentDir();
  return (
    <div class="dropzone" aria-hidden="true">
      <div class="dropzone-box">
        <CloudUpload />
        <strong>Drop to upload</strong>
        <span class="muted">to {dir === '/' ? 'Files' : dir}</span>
      </div>
    </div>
  );
}
