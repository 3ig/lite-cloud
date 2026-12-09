// Dropdown / context menu. Anchored to a button (or the pointer) on desktop; an
// action sheet on phones (CSS). Arrow keys move, Enter picks, Escape closes.
import type { ComponentChildren, ComponentType } from 'preact';
import { useLayoutEffect, useRef } from 'preact/hooks';
import { Check } from 'lucide-preact';
import { pushLayer, useFocusTrap } from './layers';

export type MenuEntry =
  | { label: string; icon?: ComponentType<{ class?: string }>; onSelect: () => void; destructive?: boolean; checked?: boolean; shortcut?: string; disabled?: boolean }
  | 'separator'
  | null | false | undefined;

type Where = { anchor: HTMLElement; align?: 'start' | 'end' } | { x: number; y: number };

export function openMenu(where: Where, items: MenuEntry[], header?: ComponentChildren): void {
  const anchor = 'anchor' in where ? where.anchor : null;
  anchor?.setAttribute('aria-expanded', 'true');
  let closeLayer = () => {};
  const close = () => { closeLayer(); anchor?.setAttribute('aria-expanded', 'false'); };
  closeLayer = pushLayer(() => <Menu where={where} items={items} header={header} close={close} />, close);
}

function Menu({ where, items, header, close }: { where: Where; items: MenuEntry[]; header?: ComponentChildren; close: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useFocusTrap(ref);

  // Position next to the anchor or the pointer, flipped to stay on screen.
  useLayoutEffect(() => {
    const m = ref.current!;
    if (matchMedia('(max-width: 640px)').matches) return;
    const mw = m.offsetWidth, mh = m.offsetHeight, vw = innerWidth, vh = innerHeight, gap = 4;
    let x: number, y: number;
    if ('anchor' in where) {
      const r = where.anchor.getBoundingClientRect();
      x = where.align === 'start' ? r.left : r.right - mw;
      y = r.bottom + gap;
      if (y + mh > vh - 8) y = Math.max(8, r.top - mh - gap);
    } else {
      x = where.x; y = where.y;
      if (x + mw > vw - 8) x = x - mw;
      if (y + mh > vh - 8) y = Math.max(8, y - mh);
    }
    m.style.left = Math.max(8, Math.min(x, vw - mw - 8)) + 'px';
    m.style.top = Math.max(8, y) + 'px';
  }, []);

  const move = (ev: KeyboardEvent) => {
    const btns = [...ref.current!.querySelectorAll<HTMLButtonElement>('.menu-item:not(:disabled)')];
    const i = btns.indexOf(document.activeElement as HTMLButtonElement);
    let n = -1;
    if (ev.key === 'ArrowDown') n = (i + 1) % btns.length;
    else if (ev.key === 'ArrowUp') n = (i - 1 + btns.length) % btns.length;
    else if (ev.key === 'Home') n = 0;
    else if (ev.key === 'End') n = btns.length - 1;
    if (n >= 0) { ev.preventDefault(); btns[n].focus(); }
  };

  return (
    <>
      <div class="menu-overlay" onClick={close} onContextMenu={ev => { ev.preventDefault(); close(); }} />
      <div ref={ref} class="menu" role="menu" tabIndex={-1} onKeyDown={move}>
        {header && <div class="menu-label">{header}</div>}
        {items.map((it, i) => {
          if (!it) return null;
          if (it === 'separator') return <div key={i} class="separator" role="separator" />;
          const Icon = it.icon;
          return (
            <button key={i} type="button" role={it.checked === undefined ? 'menuitem' : 'menuitemcheckbox'}
              aria-checked={it.checked === undefined ? undefined : it.checked} disabled={it.disabled}
              class={'menu-item' + (it.destructive ? ' destructive' : '')}
              onClick={() => { close(); it.onSelect(); }}>
              {Icon && <Icon />}
              <span class="truncate">{it.label}</span>
              {it.checked && <Check class="check" />}
              {it.shortcut && <span class="shortcut">{it.shortcut}</span>}
            </button>
          );
        })}
      </div>
    </>
  );
}
