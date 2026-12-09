// lite-cloud web UI. Plain JS; talks to the JSON API with the session cookie.
'use strict';

const { el, fmtSize, fmtDate, toast, copyText, openViewer, thumbNode } = LC;
const $ = id => document.getElementById(id);

const state = {
  user: null, server: null, path: '/', entries: [], view: 'files',
  sort: localGet('sort') || 'name', showHidden: localGet('hidden') === '1',
  searchCtl: null,
};

function localGet(k) { try { return localStorage.getItem('lc:' + k); } catch { return null; } }
function localSet(k, v) { try { v == null ? localStorage.removeItem('lc:' + k) : localStorage.setItem('lc:' + k, v); } catch {} }

// ---- API ----
class ApiError extends Error {
  constructor(status, code, message, body) { super(message); this.status = status; this.code = code; this.body = body; }
}

async function api(method, url, body) {
  const opts = { method, headers: { 'X-LC-CSRF': '1' }, credentials: 'same-origin' };
  if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  const r = await fetch(url, opts);
  if (r.status === 204) return null;
  const ct = r.headers.get('Content-Type') || '';
  const data = ct.includes('json') ? await r.json() : null;
  if (!r.ok) {
    if (r.status === 401 && !url.startsWith('/api/auth/')) showLogin();
    const e = (data && data.error) || {};
    throw new ApiError(r.status, e.code || 'http_' + r.status, e.message || r.statusText, data);
  }
  return data;
}

const q = p => encodeURIComponent(p);
const fileUrl = (e, inline) => '/api/fs/download?path=' + q(e.path) + (inline ? '&inline=1' : '');
const thumbUrl = (e, size) => '/api/fs/thumb?path=' + q(e.path) + '&size=' + size;
const joinPath = (dir, name) => (dir === '/' ? '' : dir) + '/' + name;
const parentOf = p => { const i = p.lastIndexOf('/'); return i <= 0 ? '/' : p.slice(0, i); };
const baseName = p => p.slice(p.lastIndexOf('/') + 1);

function errMsg(e) { return e instanceof ApiError ? e.message : String(e.message || e); }

// ---- login ----
function showLogin() {
  $('app').classList.add('hidden');
  $('login').classList.remove('hidden');
  $('login-form').username.focus();
}

$('login-form').addEventListener('submit', async ev => {
  ev.preventDefault();
  const f = ev.target;
  $('login-error').textContent = '';
  try {
    await api('POST', '/api/auth/login', { username: f.username.value.trim(), password: f.password.value });
    f.password.value = '';
    await boot();
  } catch (e) {
    $('login-error').textContent = e.status === 429 ? 'Too many attempts. Try again later.' : errMsg(e);
  }
});

async function boot() {
  try {
    const me = await api('GET', '/api/me');
    state.user = me.user; state.server = me.server;
  } catch (e) {
    if (e.status === 401) return showLogin();
    toast(errMsg(e));
    return;
  }
  $('login').classList.add('hidden');
  $('app').classList.remove('hidden');
  $('drawer-user').textContent = 'Signed in as ' + state.user.username;
  route();
  resumePendingUploads();
}

// ---- routing ----
function pathFromHash() {
  const h = location.hash.slice(1);
  if (h.startsWith('!')) return null;
  const p = '/' + h.replace(/^\/+/, '').split('/').filter(Boolean).map(s => { try { return decodeURIComponent(s); } catch { return s; } }).join('/');
  return p;
}
function hashFor(p) { return '#' + (p === '/' ? '/' : p.split('/').map(encodeURIComponent).join('/')); }

window.addEventListener('hashchange', route);

function route() {
  closeDrawer();
  closeSearch(false);
  const h = location.hash.slice(1);
  document.querySelectorAll('[data-nav]').forEach(a => a.classList.remove('active'));
  if (h === '!shares') return showShares();
  if (h === '!trash') return showTrash();
  if (h === '!settings') return showSettings();
  loadDir(pathFromHash() || '/');
}

function setView(name, title) {
  state.view = name;
  $('toolbar').classList.toggle('hidden', name !== 'files');
  document.querySelector(`[data-nav="${name}"]`)?.classList.add('active');
  if (title) {
    $('crumbs').replaceChildren(el('span', { class: 'title', text: title }));
    document.title = title + ' · lite-cloud';
  }
}

// ---- files view ----
function renderCrumbs(p) {
  const c = $('crumbs');
  c.replaceChildren(el('a', { href: '#/', text: 'Files' }));
  let acc = '';
  for (const part of p.split('/').filter(Boolean)) {
    acc += '/' + part;
    c.append(el('span', { class: 'sep', text: '›' }), el('a', { href: hashFor(acc), text: part }));
  }
  c.scrollLeft = c.scrollWidth;
  document.title = (p === '/' ? 'Files' : baseName(p)) + ' · lite-cloud';
}

async function loadDir(p) {
  setView('files');
  state.path = p;
  renderCrumbs(p);
  const view = $('view');
  if (!state.entries.length || state.lastPath !== p) view.replaceChildren(el('p', { class: 'empty', text: 'Loading…' }));
  try {
    const res = await api('GET', '/api/fs/list?path=' + q(p));
    if (state.path !== p) return;
    state.entries = res.entries;
    state.lastPath = p;
    renderList();
  } catch (e) {
    if (e.status === 401) return;
    view.replaceChildren(el('p', { class: 'empty' }, errMsg(e), el('br'), el('a', { href: '#/', text: 'Go to the top folder' })));
  }
}

function sorted(entries) {
  let es = state.showHidden ? entries.slice() : entries.filter(e => !e.name.startsWith('.'));
  const dirFirst = (a, b) => (a.type === 'dir') === (b.type === 'dir') ? 0 : a.type === 'dir' ? -1 : 1;
  const byName = (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
  if (state.sort === 'mtime') es.sort((a, b) => dirFirst(a, b) || (new Date(b.mtime) - new Date(a.mtime)) || byName(a, b));
  else if (state.sort === 'size') es.sort((a, b) => dirFirst(a, b) || (b.size - a.size) || byName(a, b));
  else es.sort((a, b) => dirFirst(a, b) || byName(a, b));
  return es;
}

function entryRow(e, list, opts = {}) {
  const meta = e.type === 'dir' ? fmtDate(e.mtime) : fmtSize(e.size) + ' · ' + fmtDate(e.mtime);
  const row = el('div', { class: 'row' },
    thumbNode(e, e.thumb ? thumbUrl(e, 128) : null),
    el('div', { class: 'info' }, el('div', { class: 'name', text: e.name }),
      el('div', { class: 'meta', text: opts.showPath ? parentOf(e.path) + ' · ' + meta : meta })),
    el('button', { class: 'icon-btn more', 'aria-label': 'Actions', text: '⋮',
      onclick: ev => { ev.stopPropagation(); entryActions(e); } }));
  row.addEventListener('click', () => {
    if (e.type === 'dir') location.hash = hashFor(e.path);
    else openViewer(list, list.indexOf(e), { file: fileUrl, thumb: thumbUrl });
  });
  row.addEventListener('contextmenu', ev => { ev.preventDefault(); entryActions(e); });
  return row;
}

function renderList() {
  const es = sorted(state.entries);
  const view = $('view');
  if (!es.length) {
    view.replaceChildren(el('p', { class: 'empty', text: state.entries.length ? 'Only hidden files here.' : 'This folder is empty.' }));
    return;
  }
  const list = el('div', { class: 'list' });
  for (const e of es) list.append(entryRow(e, es));
  view.replaceChildren(list);
}

$('sort-select').value = state.sort;
$('sort-select').addEventListener('change', ev => { state.sort = ev.target.value; localSet('sort', state.sort); renderList(); });
$('show-hidden').checked = state.showHidden;
$('show-hidden').addEventListener('change', ev => { state.showHidden = ev.target.checked; localSet('hidden', state.showHidden ? '1' : null); renderList(); });

// ---- sheet (action menus and dialogs) ----
function openSheet(...children) {
  const s = $('sheet');
  $('sheet-panel').replaceChildren(...children.flat().filter(c => c != null && c !== false));
  s.classList.remove('hidden');
  const first = $('sheet-panel').querySelector('input:not([type=checkbox]), select');
  if (first && matchMedia('(hover: hover)').matches) first.focus();
}
function closeSheet() { $('sheet').classList.add('hidden'); $('sheet-panel').replaceChildren(); }
$('sheet').addEventListener('click', ev => { if (ev.target === $('sheet')) closeSheet(); });
document.addEventListener('keydown', ev => { if (ev.key === 'Escape' && !$('sheet').classList.contains('hidden')) closeSheet(); });

function sheetButton(label, fn, cls) {
  return el('button', { class: 'link ' + (cls || ''), text: label, onclick: () => { closeSheet(); fn(); } });
}

// prompt-like dialog; resolves to the value or null
function askText(title, value, okLabel = 'OK', extra) {
  return new Promise(resolve => {
    const input = el('input', { type: 'text', value: value || '', autocapitalize: 'none', autocomplete: 'off' });
    const done = v => { closeSheet(); resolve(v); };
    const form = el('form', { class: 'sheet-body', onsubmit: ev => { ev.preventDefault(); done(input.value.trim() || null); } },
      el('label', {}, title, input), extra || null,
      el('div', { class: 'sheet-buttons' },
        el('button', { type: 'button', text: 'Cancel', onclick: () => done(null) }),
        el('button', { type: 'submit', class: 'primary', text: okLabel })));
    openSheet(form);
    if (value) { const dot = value.lastIndexOf('.'); input.setSelectionRange(0, dot > 0 ? dot : value.length); }
    input.focus();
  });
}

function confirmBox(title, text, okLabel = 'OK', danger) {
  return new Promise(resolve => {
    const done = v => { closeSheet(); resolve(v); };
    openSheet(el('div', { class: 'sheet-title', text: title }), text ? el('div', { class: 'sheet-sub', text }) : null,
      el('div', { class: 'sheet-buttons' },
        el('button', { text: 'Cancel', onclick: () => done(false) }),
        el('button', { class: danger ? 'primary danger' : 'primary', text: okLabel, onclick: () => done(true) })));
  });
}

function entryActions(e) {
  const isDir = e.type === 'dir';
  openSheet(
    el('div', { class: 'sheet-title', text: e.name }),
    el('div', { class: 'sheet-sub', text: (isDir ? 'Folder' : fmtSize(e.size)) + ' · ' + new Date(e.mtime).toLocaleString() }),
    isDir ? sheetButton('📂 Open', () => { location.hash = hashFor(e.path); })
      : sheetButton('👁 View', () => openViewer([e], 0, { file: fileUrl, thumb: thumbUrl })),
    isDir ? sheetButton('🗜 Download as zip', () => download('/api/fs/zip?path=' + q(e.path)))
      : sheetButton('⬇ Download', () => download(fileUrl(e, false))),
    sheetButton('🔗 Share link', () => shareDialog(e)),
    sheetButton('✏ Rename', () => renameEntry(e)),
    sheetButton('➜ Move', () => moveEntry(e)),
    state.view !== 'files' ? sheetButton('📁 Show in folder', () => { location.hash = hashFor(parentOf(e.path)); }) : null,
    sheetButton('🗑 Delete', () => deleteEntry(e), 'danger'),
  );
}

function download(url) {
  const a = el('a', { href: url, download: '' });
  document.body.append(a); a.click(); a.remove();
}

async function renameEntry(e) {
  const name = await askText('New name', e.name, 'Rename');
  if (!name || name === e.name) return;
  if (name.includes('/')) return toast('Names cannot contain "/"');
  try {
    await api('POST', '/api/fs/move', { from: e.path, to: joinPath(parentOf(e.path), name) });
    toast('Renamed');
    refresh();
  } catch (err) { toast(err.code === 'exists' ? 'Something with that name already exists' : errMsg(err)); }
}

async function moveEntry(e) {
  const dest = await pickFolder('Move "' + e.name + '" to…', parentOf(e.path), e.type === 'dir' ? e.path : null);
  if (dest == null) return;
  if (dest === parentOf(e.path)) return;
  try {
    await api('POST', '/api/fs/move', { from: e.path, to: joinPath(dest, e.name) });
    toast('Moved to ' + (dest === '/' ? 'Files' : dest));
    refresh();
  } catch (err) { toast(err.code === 'exists' ? 'The destination already has an item with that name' : errMsg(err)); }
}

// Folder picker in the sheet. exclude: a folder that can't be chosen (itself).
function pickFolder(title, start, exclude) {
  return new Promise(resolve => {
    let cur = start;
    const done = v => { closeSheet(); resolve(v); };
    async function render() {
      let res;
      try { res = await api('GET', '/api/fs/list?path=' + q(cur)); }
      catch (err) { toast(errMsg(err)); cur = '/'; return render(); }
      const dirs = res.entries.filter(x => x.type === 'dir' && x.path !== exclude && (state.showHidden || !x.name.startsWith('.')));
      const items = dirs.map(d => el('button', { class: 'link', text: '📁 ' + d.name, onclick: () => { cur = d.path; render(); } }));
      openSheet(
        el('div', { class: 'sheet-title', text: title }),
        el('div', { class: 'sheet-sub', text: 'In: ' + (cur === '/' ? 'Files' : cur) }),
        cur !== '/' ? el('button', { class: 'link', text: '⬑ Up', onclick: () => { cur = parentOf(cur); render(); } }) : null,
        ...items,
        items.length ? null : el('div', { class: 'sheet-sub', text: 'No subfolders' }),
        el('div', { class: 'sheet-buttons' },
          el('button', { text: 'Cancel', onclick: () => done(null) }),
          el('button', { class: 'primary', text: 'Move here', disabled: exclude && (cur === exclude || cur.startsWith(exclude + '/')),
            onclick: () => done(cur) })));
    }
    render();
  });
}

async function deleteEntry(e) {
  const ok = await confirmBox('Delete "' + e.name + '"?', 'It goes to the trash and is removed for good after ' + (state.server?.trash_days || 30) + ' days.', 'Delete', true);
  if (!ok) return;
  try {
    await api('POST', '/api/fs/delete', { path: e.path });
    toast('Moved to trash');
    refresh();
  } catch (err) { toast(errMsg(err)); }
}

$('mkdir-btn').addEventListener('click', async () => {
  const name = await askText('Folder name', '', 'Create');
  if (!name) return;
  try {
    await api('POST', '/api/fs/mkdir', { path: joinPath(state.path, name) });
    refresh();
  } catch (err) { toast(err.code === 'exists' ? 'That folder already exists' : errMsg(err)); }
});

function refresh() {
  if (state.view === 'files') loadDir(state.path);
  else if (state.view === 'search') runSearch($('search-input').value);
  else route();
}

// ---- share dialog ----
async function shareDialog(e) {
  const expiry = el('select', {},
    el('option', { value: '0', text: 'Never expires' }),
    el('option', { value: '3600', text: '1 hour' }),
    el('option', { value: '86400', text: '1 day' }),
    el('option', { value: '604800', text: '7 days', selected: true }),
    el('option', { value: '2592000', text: '30 days' }),
    el('option', { value: 'custom', text: 'Pick a date…' }));
  const custom = el('input', { type: 'datetime-local', class: 'hidden' });
  expiry.addEventListener('change', () => custom.classList.toggle('hidden', expiry.value !== 'custom'));
  const pw = el('input', { type: 'text', placeholder: 'Optional', autocomplete: 'off', autocapitalize: 'none' });
  const existing = el('div', { class: 'sheet-body' });
  const result = el('div', { class: 'sheet-body' });

  async function loadExisting() {
    try {
      const res = await api('GET', '/api/shares?path=' + q(e.path));
      existing.replaceChildren(...res.shares.map(sh => shareItem(sh, loadExisting)));
      if (res.shares.length) existing.prepend(el('div', { class: 'sheet-sub', text: 'Existing links' }));
    } catch {}
  }

  const form = el('form', { class: 'sheet-body', onsubmit: async ev => {
    ev.preventDefault();
    const body = { path: e.path };
    if (expiry.value === 'custom') {
      if (!custom.value) return toast('Pick a date');
      body.expires_at = new Date(custom.value).toISOString();
    } else if (expiry.value !== '0') body.expires_in = Number(expiry.value);
    if (pw.value) body.password = pw.value;
    try {
      const sh = await api('POST', '/api/shares', body);
      result.replaceChildren(el('div', { class: 'sheet-sub', text: 'New link' }), el('div', { class: 'code', text: sh.url }),
        el('div', { class: 'sheet-buttons' },
          navigator.share ? el('button', { type: 'button', text: 'Share…', onclick: () => navigator.share({ title: e.name, url: sh.url }).catch(() => {}) }) : null,
          el('button', { type: 'button', class: 'primary', text: 'Copy link', onclick: () => copyText(sh.url) })));
      pw.value = '';
      loadExisting();
    } catch (err) { toast(errMsg(err)); }
  } },
    el('label', {}, 'Expires', expiry, custom),
    el('label', {}, 'Password', pw),
    el('div', { class: 'sheet-buttons' },
      el('button', { type: 'button', text: 'Close', onclick: closeSheet }),
      el('button', { type: 'submit', class: 'primary', text: 'Create link' })));
  openSheet(el('div', { class: 'sheet-title', text: 'Share "' + e.name + '"' }),
    el('div', { class: 'sheet-sub', text: 'Anyone with the link can view and download ' + (e.type === 'dir' ? 'this folder (read-only).' : 'this file.') }),
    form, result, existing);
  loadExisting();
}

function shareItem(sh, reload) {
  const bits = [];
  bits.push(sh.expires_at ? (sh.expired ? 'expired ' : 'expires ') + new Date(sh.expires_at).toLocaleString() : 'never expires');
  if (sh.has_password) bits.push('password');
  bits.push(sh.downloads + ' download' + (sh.downloads === 1 ? '' : 's'));
  return el('div', { class: 'share-item' },
    el('div', { class: 'name', text: (sh.is_dir ? '📁 ' : '📄 ') + sh.path }),
    el('div', { class: 'meta', text: bits.join(' · ') }),
    el('div', { class: 'row-btns' },
      el('button', { text: 'Copy link', onclick: () => copyText(sh.url) }),
      el('button', { text: 'Open', onclick: () => window.open(sh.url, '_blank', 'noopener') }),
      el('button', { class: 'danger', text: 'Revoke', onclick: async () => {
        try { await api('DELETE', '/api/shares/' + sh.token); toast('Link revoked'); reload(); } catch (err) { toast(errMsg(err)); }
      } })));
}

async function showShares() {
  setView('shares', 'Share links');
  const view = $('view');
  view.replaceChildren(el('p', { class: 'empty', text: 'Loading…' }));
  try {
    const res = await api('GET', '/api/shares');
    const body = el('div', { class: 'settings' });
    if (!res.shares.length) body.append(el('p', { class: 'empty', text: 'No share links yet. Use ⋮ › Share link on a file or folder.' }));
    for (const sh of res.shares) body.append(shareItem(sh, showShares));
    view.replaceChildren(el('h2', { class: 'section-title', text: 'Share links' }), body);
  } catch (err) { view.replaceChildren(el('p', { class: 'empty', text: errMsg(err) })); }
}

// ---- trash ----
async function showTrash() {
  setView('trash', 'Trash');
  const view = $('view');
  view.replaceChildren(el('p', { class: 'empty', text: 'Loading…' }));
  try {
    const res = await api('GET', '/api/trash');
    const list = el('div', { class: 'list' });
    for (const it of res.items) {
      list.append(el('div', { class: 'row' },
        el('div', { class: 'thumb', text: it.type === 'dir' ? '📁' : LC.iconFor({ name: it.name, type: 'file', mime: '' }) }),
        el('div', { class: 'info' }, el('div', { class: 'name', text: it.name }),
          el('div', { class: 'meta', text: 'from ' + parentOf(it.path) + ' · deleted ' + fmtDate(it.deleted_at) })),
        el('div', { class: 'actions' },
          el('button', { text: 'Restore', onclick: async () => {
            try { await api('POST', '/api/trash/' + it.id + '/restore'); toast('Restored to ' + it.path); showTrash(); }
            catch (err) {
              if (err.code !== 'exists') return toast(errMsg(err));
              const name = await askText('Something is already at ' + it.path + '. Restore under a new name:', it.name + ' (restored)', 'Restore');
              if (!name) return;
              try { await api('POST', '/api/trash/' + it.id + '/restore', { to: joinPath(parentOf(it.path), name) }); showTrash(); }
              catch (err2) { toast(errMsg(err2)); }
            }
          } }),
          el('button', { class: 'danger', text: '✕', 'aria-label': 'Delete forever', onclick: async () => {
            if (!await confirmBox('Delete "' + it.name + '" forever?', 'This cannot be undone.', 'Delete forever', true)) return;
            try { await api('DELETE', '/api/trash/' + it.id); showTrash(); } catch (err) { toast(errMsg(err)); }
          } }))));
    }
    const title = el('h2', { class: 'section-title' }, 'Trash', el('span', { class: 'spacer' }),
      res.items.length ? el('button', { class: 'danger', text: 'Empty trash', onclick: async () => {
        if (!await confirmBox('Empty the trash?', 'All ' + res.items.length + ' items are deleted forever.', 'Empty trash', true)) return;
        try { await api('DELETE', '/api/trash'); showTrash(); } catch (err) { toast(errMsg(err)); }
      } }) : null);
    view.replaceChildren(title, el('p', { class: 'hint', text: 'Items are deleted for good after ' + res.retention_days + ' days.' }),
      res.items.length ? list : el('p', { class: 'empty', text: 'The trash is empty.' }));
  } catch (err) { view.replaceChildren(el('p', { class: 'empty', text: errMsg(err) })); }
}

// ---- settings ----
async function showSettings() {
  setView('settings', 'Settings');
  const view = $('view');
  const davUrl = location.origin + '/dav/';
  const tokens = el('div', { class: 'sheet-body' });
  const newToken = el('div');

  async function loadTokens() {
    try {
      const res = await api('GET', '/api/auth/tokens');
      tokens.replaceChildren(...res.tokens.map(t => el('div', { class: 'share-item' },
        el('div', { class: 'name', text: t.name }),
        el('div', { class: 'meta', text: 'created ' + fmtDate(t.created_at) + (t.last_used_at ? ' · last used ' + fmtDate(t.last_used_at) : ' · never used') }),
        el('div', { class: 'row-btns' }, el('button', { class: 'danger', text: 'Revoke', onclick: async () => {
          if (!await confirmBox('Revoke "' + t.name + '"?', 'Apps using this token are signed out.', 'Revoke', true)) return;
          try { await api('DELETE', '/api/auth/tokens/' + t.id); loadTokens(); } catch (err) { toast(errMsg(err)); }
        } })))));
      if (!res.tokens.length) tokens.append(el('div', { class: 'sheet-sub', text: 'No app tokens.' }));
    } catch (err) { tokens.replaceChildren(el('div', { text: errMsg(err) })); }
  }

  const pwCur = el('input', { type: 'password', autocomplete: 'current-password' });
  const pwNew = el('input', { type: 'password', autocomplete: 'new-password', minlength: '8' });
  const tokName = el('input', { type: 'text', placeholder: 'e.g. laptop WebDAV' });

  view.replaceChildren(el('h2', { class: 'section-title', text: 'Settings' }), el('div', { class: 'settings' },
    el('div', { class: 'panel' }, el('h3', { text: 'Account' }),
      el('p', { text: 'Signed in as ' + state.user.username + ' · lite-cloud ' + (state.server?.version || '') })),
    el('div', { class: 'panel' }, el('h3', { text: 'Change password' }),
      el('form', { onsubmit: async ev => {
        ev.preventDefault();
        try {
          await api('POST', '/api/auth/password', { current: pwCur.value, new: pwNew.value });
          toast('Password changed. Please sign in again.');
          setTimeout(showLogin, 800);
        } catch (err) { toast(errMsg(err)); }
      } },
        el('div', { class: 'field' }, el('label', { text: 'Current password' }), pwCur),
        el('div', { class: 'field' }, el('label', { text: 'New password (8+ characters)' }), pwNew),
        el('button', { class: 'primary', type: 'submit', text: 'Change password' }))),
    el('div', { class: 'panel' }, el('h3', { text: 'App tokens' }),
      el('p', { class: 'hint', text: 'Long-lived tokens for apps, scripts and WebDAV (use the token as the WebDAV password). Each can be revoked.' }),
      tokens,
      el('form', { onsubmit: async ev => {
        ev.preventDefault();
        try {
          const res = await api('POST', '/api/auth/tokens', { name: tokName.value || 'token' });
          tokName.value = '';
          newToken.replaceChildren(el('p', { class: 'hint', text: 'Copy it now, it is not shown again:' }),
            el('div', { class: 'code', text: res.token }),
            el('button', { type: 'button', text: 'Copy', onclick: () => copyText(res.token) }));
          loadTokens();
        } catch (err) { toast(errMsg(err)); }
      } }, el('div', { class: 'field' }, el('label', { text: 'New token name' }), tokName),
        el('button', { type: 'submit', text: 'Create token' })),
      newToken),
    state.server?.webdav ? el('div', { class: 'panel' }, el('h3', { text: 'WebDAV' }),
      el('p', { class: 'hint', text: 'Mount your files on a computer. Username: ' + state.user.username + ', password: your password or an app token.' }),
      el('div', { class: 'code', text: davUrl })) : null));
  loadTokens();
}

// ---- search ----
function openSearch() {
  $('searchbar').classList.remove('hidden');
  $('search-input').focus();
}
function closeSearch(reload = true) {
  if (state.searchCtl) state.searchCtl.abort();
  if ($('searchbar').classList.contains('hidden')) return;
  $('searchbar').classList.add('hidden');
  $('search-input').value = '';
  if (reload && state.view === 'search') loadDir(state.path);
}
$('search-btn').addEventListener('click', () => $('searchbar').classList.contains('hidden') ? openSearch() : closeSearch());
$('search-close').addEventListener('click', () => closeSearch());
let searchTimer;
$('search-input').addEventListener('input', ev => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => runSearch(ev.target.value), 300);
});
$('search-input').addEventListener('keydown', ev => { if (ev.key === 'Enter') { clearTimeout(searchTimer); runSearch(ev.target.value); } });

async function runSearch(text) {
  text = text.trim();
  if (state.searchCtl) state.searchCtl.abort();
  if (!text) { if (state.view === 'search') loadDir(state.path); return; }
  setView('search');
  $('toolbar').classList.add('hidden');
  const ctl = new AbortController();
  state.searchCtl = ctl;
  const base = state.path;
  const status = el('p', { class: 'hint', text: 'Searching ' + (base === '/' ? 'all files' : base) + '…' });
  const list = el('div', { class: 'list' });
  const results = [];
  $('view').replaceChildren(status, list);
  try {
    const r = await fetch('/api/fs/search?path=' + q(base) + '&q=' + q(text) + '&limit=1000', { signal: ctl.signal, credentials: 'same-origin' });
    if (!r.ok) { const d = await r.json().catch(() => ({})); throw new Error(d.error?.message || r.statusText); }
    const reader = r.body.getReader();
    const dec = new TextDecoder();
    let buf = '';
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, nl); buf = buf.slice(nl + 1);
        if (!line) continue;
        const msg = JSON.parse(line);
        if (msg.entry) { results.push(msg.entry); list.append(entryRow(msg.entry, results, { showPath: true })); }
        else if (msg.done) status.textContent = msg.count + ' result' + (msg.count === 1 ? '' : 's') + (msg.truncated ? ' (showing the first ' + msg.count + ')' : '') + ' for "' + text + '"';
      }
    }
  } catch (err) {
    if (err.name !== 'AbortError') status.textContent = 'Search failed: ' + errMsg(err);
  }
}

// ---- drawer ----
function closeDrawer() { $('drawer').classList.add('hidden'); }
$('nav-btn').addEventListener('click', () => $('drawer').classList.remove('hidden'));
$('drawer').addEventListener('click', ev => { if (ev.target === $('drawer') || ev.target.tagName === 'A') closeDrawer(); });
$('logout-btn').addEventListener('click', async () => {
  try { await api('POST', '/api/auth/logout'); } catch {}
  closeDrawer();
  showLogin();
});

// ---- uploads ----
// Files are sent in chunks (server's chunk_size, 32 MB). The upload id is
// remembered in localStorage per file, so after a dropped connection or a
// page reload, picking the same file again continues where it stopped.
const uploadQueue = [];
let uploading = false;

$('upload-btn').addEventListener('click', () => $('file-input').click());
$('file-input').addEventListener('change', ev => { addUploads([...ev.target.files], state.path); ev.target.value = ''; });
$('uploads-close').addEventListener('click', () => $('uploads').classList.add('hidden'));

let dragDepth = 0;
document.addEventListener('dragenter', ev => { if (ev.dataTransfer?.types.includes('Files') && state.view === 'files') { dragDepth++; $('drop').classList.remove('hidden'); } });
document.addEventListener('dragleave', () => { if (--dragDepth <= 0) { dragDepth = 0; $('drop').classList.add('hidden'); } });
document.addEventListener('dragover', ev => { if (ev.dataTransfer?.types.includes('Files')) ev.preventDefault(); });
document.addEventListener('drop', ev => {
  if (!ev.dataTransfer?.files.length) return;
  ev.preventDefault(); dragDepth = 0; $('drop').classList.add('hidden');
  if (state.view === 'files') addUploads([...ev.dataTransfer.files], state.path);
});

function uploadKey(file, target) { return 'up:' + target + ':' + file.size + ':' + file.lastModified; }

function addUploads(fileList, dir) {
  for (const file of fileList) {
    const item = { file, target: joinPath(dir, file.name), status: 'queued', sent: 0, overwrite: false };
    item.node = uploadNode(item);
    $('uploads-list').append(item.node.root);
    uploadQueue.push(item);
  }
  $('uploads').classList.remove('hidden');
  pumpUploads();
}

function uploadNode(item) {
  const bar = el('div');
  const pct = el('span', { text: 'queued' });
  const btn = el('button', { text: 'Cancel' });
  const root = el('div', { class: 'up' }, el('div', { class: 'up-name', text: item.target }), el('div', { class: 'bar' }, bar),
    el('div', { class: 'up-meta' }, pct, btn));
  btn.addEventListener('click', () => {
    if (item.status === 'done' || item.status === 'cancelled') { root.remove(); return; }
    if (item.status === 'error') { item.status = 'queued'; root.classList.remove('err'); uploadQueue.push(item); pumpUploads(); return; }
    item.status = 'cancelled';
    item.xhr?.abort();
    if (item.id) api('DELETE', '/api/uploads/' + item.id).catch(() => {});
    localSet(uploadKey(item.file, item.target), null);
    pct.textContent = 'cancelled'; btn.textContent = 'Remove';
  });
  return { root, bar, pct, btn };
}

function updateUploadsTitle() {
  const active = uploadQueue.length + (uploading ? 1 : 0);
  $('uploads-title').textContent = active ? 'Uploading (' + active + ' left)' : 'Uploads';
}

async function pumpUploads() {
  if (uploading) return;
  uploading = true;
  while (uploadQueue.length) {
    const item = uploadQueue.shift();
    if (item.status === 'cancelled') continue;
    updateUploadsTitle();
    try { await runUpload(item); }
    catch (err) {
      if (item.status === 'cancelled') continue;
      item.status = 'error';
      item.node.root.classList.add('err');
      item.node.pct.textContent = errMsg(err);
      item.node.btn.textContent = 'Retry';
    }
  }
  uploading = false;
  updateUploadsTitle();
}

function sleep(ms) { return new Promise(r => setTimeout(r, ms)); }

async function runUpload(item) {
  const { file, node } = item;
  const key = uploadKey(file, item.target);
  item.status = 'uploading';
  node.btn.textContent = 'Cancel';
  let up = null;
  const saved = localGet(key);
  if (saved) {
    try { up = await api('GET', '/api/uploads/' + saved); } catch { up = null; }
    if (up && (up.size !== file.size || up.path !== item.target)) up = null;
  }
  if (!up) {
    try {
      up = await api('POST', '/api/uploads', { path: item.target, size: file.size, overwrite: item.overwrite, mtime: new Date(file.lastModified).toISOString() });
    } catch (err) {
      if (err.code === 'exists' && !item.overwrite) {
        if (await confirmBox('"' + file.name + '" already exists', 'Replace the existing file?', 'Replace', true)) {
          item.overwrite = true;
          return runUpload(item);
        }
        item.status = 'cancelled'; node.pct.textContent = 'skipped'; node.btn.textContent = 'Remove';
        return;
      }
      throw err;
    }
    localSet(key, up.id);
  }
  item.id = up.id;
  const chunk = up.chunk_size || 32 * 1024 * 1024;
  let failures = 0;
  const started = Date.now(), startOffset = up.offset;
  while (!up.done) {
    if (item.status === 'cancelled') return;
    if (up.offset === up.size) { up = await api('POST', '/api/uploads/' + up.id + '/complete', {}); break; }
    const end = Math.min(up.offset + chunk, up.size);
    try {
      up = await putChunk(item, up, file.slice(up.offset, end), (loaded) => {
        const done = up.offset + loaded;
        node.bar.style.width = (100 * done / file.size).toFixed(1) + '%';
        const secs = (Date.now() - started) / 1000;
        const rate = secs > 1 ? (done - startOffset) / secs : 0;
        node.pct.textContent = fmtSize(done) + ' / ' + fmtSize(file.size) + (rate ? ' · ' + fmtSize(rate) + '/s' : '');
      });
      failures = 0;
    } catch (err) {
      if (item.status === 'cancelled') return;
      if (err.body?.upload) { up = err.body.upload; if (err.code === 'offset_mismatch') continue; }
      if (err.status && err.status < 500 && err.status !== 408 && err.status !== 429) throw err;
      if (++failures > 8) throw new Error('connection lost; press Retry to continue');
      node.pct.textContent = 'connection problem, retrying…';
      await sleep(Math.min(30000, 1000 * 2 ** failures));
      try { up = await api('GET', '/api/uploads/' + up.id); } catch {}
    }
  }
  localSet(key, null);
  item.status = 'done';
  node.bar.style.width = '100%';
  node.pct.textContent = 'done · ' + fmtSize(file.size);
  node.btn.textContent = 'Remove';
  if (state.view === 'files' && parentOf(item.target) === state.path) loadDir(state.path);
}

// XHR (not fetch) so we get upload progress events.
function putChunk(item, up, blob, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    item.xhr = xhr;
    xhr.open('PUT', '/api/uploads/' + up.id);
    xhr.setRequestHeader('X-LC-CSRF', '1');
    xhr.setRequestHeader('Upload-Offset', String(up.offset));
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.upload.onprogress = ev => onProgress(ev.loaded);
    xhr.onload = () => {
      let data = null;
      try { data = JSON.parse(xhr.responseText); } catch {}
      if (xhr.status >= 200 && xhr.status < 300) return resolve(data);
      if (xhr.status === 401) showLogin();
      const e = data?.error || {};
      reject(new ApiError(xhr.status, e.code || 'http_' + xhr.status, e.message || 'upload failed', data));
    };
    xhr.onerror = () => reject(new Error('network error'));
    xhr.onabort = () => reject(new Error('aborted'));
    xhr.send(blob);
  });
}

// Tell the user about unfinished uploads left from a previous visit.
async function resumePendingUploads() {
  try {
    const res = await api('GET', '/api/uploads');
    const pending = res.uploads.filter(u => !u.done);
    if (pending.length) toast(pending.length + ' unfinished upload' + (pending.length > 1 ? 's' : '') + '. Upload the same file again to the same folder to continue.', 6000);
  } catch {}
}

window.addEventListener('beforeunload', ev => { if (uploading) { ev.preventDefault(); ev.returnValue = ''; } });

boot();
