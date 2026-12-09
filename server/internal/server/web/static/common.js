// Shared helpers for the app and the public share page. No framework.
'use strict';

const LC = (() => {
  function el(tag, attrs, ...children) {
    const e = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k === 'class') e.className = v;
        else if (k === 'text') e.textContent = v;
        else if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
        else e.setAttribute(k, v === true ? '' : v);
      }
    }
    for (const c of children.flat()) {
      if (c == null || c === false) continue;
      e.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
    return e;
  }

  function fmtSize(n) {
    if (n == null) return '';
    const u = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0;
    while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
    return (i === 0 ? n : n.toFixed(n < 10 ? 1 : 0)) + ' ' + u[i];
  }

  function fmtDate(s) {
    if (!s) return '';
    const d = new Date(s);
    const now = new Date();
    const sameYear = d.getFullYear() === now.getFullYear();
    if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    return d.toLocaleDateString([], sameYear ? { day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short', year: 'numeric' });
  }

  function kindOf(entry) {
    if (entry.type === 'dir') return 'dir';
    const m = entry.mime || '';
    const ext = (entry.name.split('.').pop() || '').toLowerCase();
    if (['heic', 'heif', 'tif', 'tiff'].includes(ext)) return 'image-thumb';
    if (m.startsWith('image/')) return 'image';
    if (m.startsWith('video/')) return 'video';
    if (m.startsWith('audio/')) return 'audio';
    if (m === 'application/pdf') return 'pdf';
    if (m.startsWith('text/') || ['application/json', 'application/xml', 'application/x-subrip'].includes(m)) return 'text';
    return 'other';
  }

  function iconFor(entry) {
    switch (kindOf(entry)) {
      case 'dir': return '📁';
      case 'image': case 'image-thumb': return '🖼';
      case 'video': return '🎬';
      case 'audio': return '🎵';
      case 'pdf': return '📕';
      case 'text': return '📄';
    }
    const ext = (entry.name.split('.').pop() || '').toLowerCase();
    if (['zip', '7z', 'rar', 'gz', 'tar', 'xz'].includes(ext)) return '🗜';
    if (['doc', 'docx', 'odt', 'rtf'].includes(ext)) return '📝';
    if (['xls', 'xlsx', 'ods', 'csv'].includes(ext)) return '📊';
    if (['ppt', 'pptx', 'odp'].includes(ext)) return '📽';
    if (ext === 'apk') return '📦';
    return '📄';
  }

  let toastTimer;
  function toast(msg, ms = 2500) {
    const t = document.getElementById('toast');
    t.textContent = msg;
    t.classList.remove('hidden');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.add('hidden'), ms);
  }

  async function copyText(text) {
    try { await navigator.clipboard.writeText(text); toast('Copied'); }
    catch { window.prompt('Copy this:', text); }
  }

  // ---- viewer ----
  // items: entries; idx: index to show; urls: {file(entry, inline), thumb(entry, size)}
  function openViewer(items, idx, urls) {
    const v = document.getElementById('viewer');
    const viewable = items.filter(e => e.type === 'file');
    let i = Math.max(0, viewable.indexOf(items[idx]));
    let cleanup = () => {};

    function close() {
      cleanup();
      v.classList.add('hidden');
      v.replaceChildren();
      document.removeEventListener('keydown', onKey);
      if (history.state && history.state.viewer) history.back();
    }
    function onKey(ev) {
      if (ev.key === 'Escape') close();
      else if (ev.key === 'ArrowLeft') go(-1);
      else if (ev.key === 'ArrowRight') go(1);
    }
    function go(d) {
      const n = i + d;
      if (n < 0 || n >= viewable.length) return;
      i = n; render();
    }
    function render() {
      cleanup(); cleanup = () => {};
      const e = viewable[i];
      const kind = kindOf(e);
      const body = el('div', { class: 'viewer-body' });
      const bar = el('div', { class: 'viewer-bar' },
        el('button', { class: 'icon-btn', 'aria-label': 'Close', onclick: close, text: '✕' }),
        el('span', { class: 'vname', text: e.name }),
        el('a', { href: urls.file(e, false), 'aria-label': 'Download', title: 'Download', text: '⬇' }));
      if (kind === 'image') {
        body.append(el('img', { src: urls.file(e, true), alt: e.name }));
      } else if (kind === 'image-thumb') {
        body.append(el('img', { src: urls.thumb(e, 1024), alt: e.name }));
      } else if (kind === 'video') {
        const vid = el('video', { src: urls.file(e, true), controls: true, autoplay: true, playsinline: true, preload: 'metadata' });
        body.append(vid);
        cleanup = () => { vid.pause(); vid.removeAttribute('src'); vid.load(); };
      } else if (kind === 'audio') {
        const au = el('audio', { src: urls.file(e, true), controls: true, autoplay: true, preload: 'metadata' });
        body.append(el('div', { class: 'nopreview' }, el('div', { class: 'big', text: '🎵' }), el('div', { text: e.name }), au));
        cleanup = () => { au.pause(); au.removeAttribute('src'); au.load(); };
      } else if (kind === 'pdf') {
        const mobile = matchMedia('(hover: none)').matches;
        if (mobile) {
          body.append(el('div', { class: 'nopreview' }, el('div', { class: 'big', text: '📕' }), el('div', { text: e.name }),
            el('a', { href: urls.file(e, true), target: '_blank', rel: 'noopener', text: 'Open PDF' })));
        } else {
          body.append(el('iframe', { src: urls.file(e, true), title: e.name }));
        }
      } else if (kind === 'text' && e.size < 2 * 1024 * 1024) {
        const pre = el('pre', { text: 'Loading…' });
        body.append(pre);
        fetch(urls.file(e, true), { credentials: 'same-origin' }).then(r => r.ok ? r.text() : Promise.reject(r.status))
          .then(t => { pre.textContent = t; }).catch(() => { pre.textContent = 'Could not load the file.'; });
      } else {
        body.append(el('div', { class: 'nopreview' }, el('div', { class: 'big', text: iconFor(e) }),
          el('div', { text: e.name }), el('div', { text: fmtSize(e.size) }),
          el('a', { href: urls.file(e, false), text: 'Download' })));
      }
      if (viewable.length > 1) {
        if (i > 0) body.append(el('button', { class: 'viewer-nav prev', 'aria-label': 'Previous', onclick: () => go(-1), text: '‹' }));
        if (i < viewable.length - 1) body.append(el('button', { class: 'viewer-nav next', 'aria-label': 'Next', onclick: () => go(1), text: '›' }));
      }
      // Swipe between files (one finger, mostly horizontal).
      let sx = null, sy = 0;
      body.addEventListener('touchstart', ev => {
        if (ev.touches.length !== 1 || kind === 'pdf' || kind === 'text') { sx = null; return; }
        sx = ev.touches[0].clientX; sy = ev.touches[0].clientY;
      }, { passive: true });
      body.addEventListener('touchend', ev => {
        if (sx == null || (window.visualViewport && visualViewport.scale > 1.05)) return;
        const dx = ev.changedTouches[0].clientX - sx, dy = ev.changedTouches[0].clientY - sy;
        if (Math.abs(dx) > 60 && Math.abs(dx) > 2 * Math.abs(dy)) go(dx < 0 ? 1 : -1);
        sx = null;
      });
      v.replaceChildren(bar, body);
    }
    v.classList.remove('hidden');
    document.addEventListener('keydown', onKey);
    history.pushState({ viewer: true }, '');
    const onPop = () => { window.removeEventListener('popstate', onPop); if (!v.classList.contains('hidden')) { history.replaceState(null, ''); cleanup(); v.classList.add('hidden'); v.replaceChildren(); document.removeEventListener('keydown', onKey); } };
    window.addEventListener('popstate', onPop);
    render();
  }

  function thumbNode(entry, url) {
    const box = el('div', { class: 'thumb' }, el('span', { text: iconFor(entry) }));
    if (entry.thumb && url) {
      const img = el('img', { loading: 'lazy', decoding: 'async', alt: '', src: url });
      img.addEventListener('load', () => img.classList.add('loaded'));
      img.addEventListener('error', () => img.remove());
      box.append(img);
    }
    return box;
  }

  return { el, fmtSize, fmtDate, kindOf, iconFor, toast, copyText, openViewer, thumbNode };
})();
