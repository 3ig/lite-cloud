// Toasts (shadcn's Sonner look): stacked bottom-right, bottom on phones.
import { signal } from '@preact/signals';
import { CircleAlert, CircleCheck, Info, X } from 'lucide-preact';

type Variant = 'info' | 'success' | 'error';
interface Toast { id: number; msg: string; variant: Variant }

const toasts = signal<Toast[]>([]);
let nextId = 1;

export function toast(msg: string, opts: { variant?: Variant; duration?: number } = {}): void {
  const t: Toast = { id: nextId++, msg, variant: opts.variant || 'info' };
  toasts.value = [...toasts.value.slice(-3), t];
  setTimeout(() => dismiss(t.id), opts.duration ?? (t.variant === 'error' ? 6000 : 3500));
}
toast.success = (msg: string) => toast(msg, { variant: 'success' });
toast.error = (msg: string) => toast(msg, { variant: 'error' });

function dismiss(id: number) { toasts.value = toasts.value.filter(t => t.id !== id); }

export function Toaster() {
  return (
    <div class="toaster" role="region" aria-label="Notifications" aria-live="polite">
      {toasts.value.map(t => (
        <div key={t.id} class={'toast ' + t.variant} role={t.variant === 'error' ? 'alert' : 'status'}>
          {t.variant === 'success' ? <CircleCheck /> : t.variant === 'error' ? <CircleAlert /> : <Info />}
          <div class="toast-msg">{t.msg}</div>
          <button type="button" class="btn btn-ghost btn-icon btn-sm toast-close"
            aria-label="Dismiss" onClick={() => dismiss(t.id)}><X /></button>
        </div>
      ))}
    </div>
  );
}

export async function copyText(text: string, what = 'Link'): Promise<void> {
  try { await navigator.clipboard.writeText(text); toast.success(what + ' copied to the clipboard'); }
  catch { window.prompt('Copy this:', text); }
}
