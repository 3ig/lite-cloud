// Dialogs: centred on desktop, a bottom sheet on phones (CSS). Opened with
// openDialog(); confirmDialog() and promptDialog() cover the common cases.
import type { ComponentChildren, VNode } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { X } from 'lucide-preact';
import { pushLayer, useFocusTrap, useScrollLock } from './layers';
import { Button } from './Button';

type DialogProps = {
  title: ComponentChildren;
  description?: ComponentChildren;
  onClose: () => void;
  wide?: boolean;
  children?: ComponentChildren;
  footer?: ComponentChildren;
};

export function Dialog({ title, description, onClose, wide, children, footer }: DialogProps) {
  const ref = useRef<HTMLDivElement>(null);
  useFocusTrap(ref);
  useScrollLock();
  return (
    <>
      <div class="overlay" onClick={onClose} />
      <div ref={ref} class={'dialog' + (wide ? ' wide' : '')} role="dialog" aria-modal="true" aria-labelledby="dialog-title" tabIndex={-1}>
        <div class="dialog-head">
          <h2 class="dialog-title" id="dialog-title">{title}</h2>
          {description && <p class="dialog-desc">{description}</p>}
        </div>
        {children}
        {footer && <div class="dialog-foot">{footer}</div>}
        <Button variant="ghost" size="icon-sm" class="dialog-close" aria-label="Close" onClick={onClose}><X /></Button>
      </div>
    </>
  );
}

// Opens a dialog and resolves with the value passed to `done`, or `fallback` when
// it is dismissed (Escape, clicking outside, the close button).
export function openDialog<T>(render: (done: (v: T) => void) => VNode, fallback: T): Promise<T> {
  return new Promise(resolve => {
    let settled = false;
    let close = () => {};
    const done = (v: T) => { if (settled) return; settled = true; close(); resolve(v); };
    close = pushLayer(() => render(done), () => done(fallback));
  });
}

export function confirmDialog(opts: { title: string; description?: string; confirm?: string; destructive?: boolean }): Promise<boolean> {
  return openDialog<boolean>(done => (
    <Dialog title={opts.title} description={opts.description} onClose={() => done(false)}
      footer={<>
        <Button variant="outline" onClick={() => done(false)}>Cancel</Button>
        <Button variant={opts.destructive ? 'destructive' : 'default'} data-autofocus onClick={() => done(true)}>{opts.confirm || 'OK'}</Button>
      </>} />
  ), false);
}

type PromptOpts = {
  title: string;
  description?: string;
  label: string;
  value?: string;
  confirm?: string;
  placeholder?: string;
  selectStem?: boolean;               // select the name without its extension (renames)
  validate?: (v: string) => string | null;
};

export function promptDialog(opts: PromptOpts): Promise<string | null> {
  return openDialog<string | null>(done => <PromptBody opts={opts} done={done} />, null);
}

function PromptBody({ opts, done }: { opts: PromptOpts; done: (v: string | null) => void }) {
  const [value, setValue] = useState(opts.value || '');
  const [error, setError] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  // Runs after the Dialog's focus trap (child effects run first): select the name,
  // without the extension for files, so typing replaces it.
  useEffect(() => {
    const el = input.current;
    if (!el) return;
    const v = opts.value || '';
    const dot = opts.selectStem ? v.lastIndexOf('.') : -1;
    el.focus();
    el.setSelectionRange(0, dot > 0 ? dot : v.length);
  }, []);
  const submit = (ev: Event) => {
    ev.preventDefault();
    const v = value.trim();
    if (!v) { setError('Enter a name'); return; }
    const err = opts.validate?.(v) || null;
    if (err) { setError(err); return; }
    done(v);
  };
  return (
    <Dialog title={opts.title} description={opts.description} onClose={() => done(null)}>
      <form class="stack" onSubmit={submit}>
        <div class="field">
          <label class="label" for="prompt-input">{opts.label}</label>
          <input id="prompt-input" ref={input} class="input" data-autofocus value={value} placeholder={opts.placeholder}
            autocomplete="off" autocapitalize="none" spellcheck={false} aria-invalid={error ? 'true' : undefined}
            onInput={e => { setValue(e.currentTarget.value); setError(null); }} />
          {error && <p class="error-text">{error}</p>}
        </div>
        <div class="dialog-foot">
          <Button variant="outline" onClick={() => done(null)}>Cancel</Button>
          <Button type="submit">{opts.confirm || 'OK'}</Button>
        </div>
      </form>
    </Dialog>
  );
}
