// Public share page: /s/<token>. Read-only, no login.
'use strict';

(() => {
  const { el, fmtSize, fmtDate, kindOf, iconFor, openViewer, thumbNode } = LC;
  const token = location.pathname.split('/')[2];
  const base = '/s/' + encodeURIComponent(token);
  const q = encodeURIComponent;
  const view = document.getElementById('share-view');
  const crumbs = document.getElementById('crumbs');
  let info = null;

  const fileUrl = (e, inline) => base + '/file?path=' + q(e.path) + (inline ? '&inline=1' : '');
  const thumbUrl = (e, size) => base + '/thumb?path=' + q(e.path) + '&size=' + size;
  const urls = { file: fileUrl, thumb: thumbUrl };

  function message(icon, text) {
    view.replaceChildren(el('div', { class: 'share-hero' }, el('div', { class: 'big', text: icon }), el('h2', { text })));
  }

  async function load() {
    let r;
    try { r = await fetch(base + '/info', { credentials: 'same-origin' }); }
    catch { return message('⚠', 'Could not reach the server.'); }
    if (r.status === 410) return message('⌛', 'This link has expired.');
    if (r.status === 404) return message('🔍', 'This link does not exist or was removed.');
    if (!r.ok) return message('⚠', 'Something went wrong.');
    info = await r.json();
    if (info.has_password && !info.unlocked) return askPassword();
    if (info.type === 'dir') return showDir(location.hash ? decodeURIComponent(location.hash.slice(1)) : '/');
    showFile();
  }

  function askPassword(err) {
    const pw = el('input', { type: 'password', autocomplete: 'off', required: true });
    const msg = el('p', { class: 'error', text: err || '' });
    view.replaceChildren(el('div', { class: 'login' }, el('form', { class: 'card', onsubmit: async ev => {
      ev.preventDefault();
      const r = await fetch(base + '/unlock', { method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password: pw.value }) });
      if (r.status === 204) return load();
      if (r.status === 429) return askPassword('Too many attempts. Try again later.');
      if (r.status === 410) return message('⌛', 'This link has expired.');
      askPassword('Wrong password.');
    } }, el('h1', { text: '🔒 Protected link' }), el('label', {}, 'Password', pw), msg,
      el('button', { class: 'primary', type: 'submit', text: 'Open' }))));
    pw.focus();
  }

  function expiryNote() {
    return info.expires_at ? el('div', { class: 'hint', text: 'Link expires ' + new Date(info.expires_at).toLocaleString() }) : null;
  }

  function showFile() {
    const e = info.entry;
    document.title = e.name + ' · shared';
    crumbs.replaceChildren(el('span', { class: 'title', text: e.name }));
    const kind = kindOf(e);
    let preview = el('div', { class: 'big', text: iconFor(e) });
    if (kind === 'image') preview = el('img', { class: 'preview', src: fileUrl(e, true), alt: e.name });
    else if (kind === 'image-thumb' && e.thumb) preview = el('img', { class: 'preview', src: thumbUrl(e, 1024), alt: e.name });
    else if (kind === 'video') preview = el('video', { src: fileUrl(e, true), controls: true, playsinline: true, preload: 'metadata' });
    else if (kind === 'audio') preview = el('audio', { src: fileUrl(e, true), controls: true, preload: 'metadata' });
    view.replaceChildren(el('div', { class: 'share-hero' }, preview, el('h2', { text: e.name }),
      el('div', { class: 'hint', text: fmtSize(e.size) + ' · ' + fmtDate(e.mtime) }),
      el('div', { class: 'share-actions' },
        el('a', { class: 'button primary', href: fileUrl(e, false), text: '⬇ Download' }),
        ['pdf', 'text'].includes(kind) ? el('a', { class: 'button', href: fileUrl(e, true), target: '_blank', rel: 'noopener', text: 'Open' }) : null),
      expiryNote()));
  }

  async function showDir(path) {
    const rootName = info.entry.name;
    document.title = rootName + ' · shared';
    crumbs.replaceChildren(el('a', { href: '#/', text: rootName }));
    let acc = '';
    for (const part of path.split('/').filter(Boolean)) {
      acc += '/' + part;
      crumbs.append(el('span', { class: 'sep', text: '›' }), el('a', { href: '#' + encodeURIComponent(acc), text: part }));
    }
    const r = await fetch(base + '/list?path=' + q(path), { credentials: 'same-origin' });
    if (r.status === 410) return message('⌛', 'This link has expired.');
    if (r.status === 401) return askPassword();
    if (!r.ok) return message('🔍', 'Folder not found.');
    const res = await r.json();
    const es = res.entries.filter(e => !e.name.startsWith('.'));
    const list = el('div', { class: 'list' });
    for (const e of es) {
      const row = el('div', { class: 'row' }, thumbNode(e, e.thumb ? thumbUrl(e, 128) : null),
        el('div', { class: 'info' }, el('div', { class: 'name', text: e.name }),
          el('div', { class: 'meta', text: e.type === 'dir' ? fmtDate(e.mtime) : fmtSize(e.size) + ' · ' + fmtDate(e.mtime) })),
        e.type === 'dir' ? el('span', { class: 'more', text: '›' })
          : el('a', { class: 'icon-btn more', href: fileUrl(e, false), 'aria-label': 'Download', text: '⬇', onclick: ev => ev.stopPropagation() }));
      row.addEventListener('click', () => {
        if (e.type === 'dir') location.hash = encodeURIComponent(e.path);
        else openViewer(es, es.indexOf(e), urls);
      });
      list.append(row);
    }
    view.replaceChildren(
      el('div', { class: 'toolbar' }, el('span', { class: 'hint', text: es.length + ' item' + (es.length === 1 ? '' : 's') }),
        el('span', { class: 'spacer' }),
        el('a', { class: 'button primary', href: base + '/zip?path=' + q(path), text: '🗜 Download all (zip)' })),
      es.length ? list : el('p', { class: 'empty', text: 'This folder is empty.' }),
      el('div', { class: 'share-hero' }, expiryNote()));
  }

  window.addEventListener('hashchange', () => { if (info && info.type === 'dir' && (!info.has_password || info.unlocked)) showDir(decodeURIComponent(location.hash.slice(1)) || '/'); });
  load();
})();
