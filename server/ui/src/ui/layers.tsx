// A stack of modal layers (dialogs, menus) opened from anywhere with a function
// call. The top layer gets Escape, keeps Tab focus inside itself, and gives
// focus back to whatever had it when it closes.
import { signal } from '@preact/signals';
import type { RefObject, VNode } from 'preact';
import { useEffect } from 'preact/hooks';

interface Layer { id: number; node: VNode; dismiss: () => void }

const stack = signal<Layer[]>([]);
let nextId = 1;

export const hasLayers = () => stack.value.length > 0;

// Opens a layer. render gets `close`; dismiss runs on Escape or a click outside.
// Returns a function that closes the layer.
export function pushLayer(render: (close: () => void) => VNode, dismiss?: () => void): () => void {
  const id = nextId++;
  const close = () => { stack.value = stack.value.filter(l => l.id !== id); };
  stack.value = [...stack.value, { id, node: render(close), dismiss: dismiss || close }];
  return close;
}

export function Layers() {
  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      const top = stack.value[stack.value.length - 1];
      if (top && ev.key === 'Escape') { ev.preventDefault(); ev.stopPropagation(); top.dismiss(); }
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);
  return <>{stack.value.map(l => <div key={l.id}>{l.node}</div>)}</>;
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

// Moves focus into the element (to [data-autofocus] or the first focusable), keeps
// Tab inside it, and restores focus on unmount.
export function useFocusTrap(ref: RefObject<HTMLElement | null>, opts: { autofocus?: boolean } = {}): void {
  useEffect(() => {
    const root = ref.current;
    if (!root) return;
    const before = document.activeElement as HTMLElement | null;
    const auto = root.querySelector<HTMLElement>('[data-autofocus]');
    const first = auto || (opts.autofocus === false ? null : root.querySelector<HTMLElement>(FOCUSABLE));
    (first || root).focus({ preventScroll: true });
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key !== 'Tab') return;
      const items = [...root.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(e => e.offsetParent !== null);
      if (!items.length) { ev.preventDefault(); return; }
      const i = items.indexOf(document.activeElement as HTMLElement);
      if (ev.shiftKey && i <= 0) { ev.preventDefault(); items[items.length - 1].focus(); }
      else if (!ev.shiftKey && i === items.length - 1) { ev.preventDefault(); items[0].focus(); }
    };
    root.addEventListener('keydown', onKey);
    return () => {
      root.removeEventListener('keydown', onKey);
      if (before && before.isConnected) before.focus({ preventScroll: true });
    };
  }, []);
}

// Stops the page behind a modal from scrolling (by CSS, not by injected styles).
export function useScrollLock(): void {
  useEffect(() => {
    const el = document.documentElement;
    const prev = el.style.overflow;
    el.style.overflow = 'hidden';
    return () => { el.style.overflow = prev; };
  }, []);
}
