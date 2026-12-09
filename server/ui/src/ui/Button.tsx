import type { AnchorHTMLAttributes, ButtonHTMLAttributes, ComponentChildren, Ref } from 'preact';

export type Variant = 'default' | 'destructive' | 'outline' | 'secondary' | 'ghost' | 'ghost-destructive';
export type Size = 'default' | 'sm' | 'lg' | 'icon' | 'icon-sm';

type Props = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'size'> & {
  variant?: Variant;
  size?: Size;
  block?: boolean;
  children?: ComponentChildren;
  ref?: Ref<HTMLButtonElement>;
};

export function btnClass(variant: Variant = 'default', size: Size = 'default', extra?: string, block?: boolean): string {
  const s = size === 'icon' ? 'btn-icon' : size === 'icon-sm' ? 'btn-icon btn-sm' : size === 'default' ? '' : 'btn-' + size;
  return ['btn', 'btn-' + variant, s, block ? 'btn-block' : '', extra || ''].filter(Boolean).join(' ');
}

export function Button({ variant, size, block, class: cls, type = 'button', children, ...rest }: Props) {
  return <button type={type} class={btnClass(variant, size, typeof cls === 'string' ? cls : undefined, block)} {...rest}>{children}</button>;
}

// An <a> that looks like a button (downloads, external links).
export function LinkButton({ variant, size, class: cls, children, ...rest }: AnchorHTMLAttributes<HTMLAnchorElement> & { variant?: Variant; size?: Size; children?: ComponentChildren }) {
  return <a class={btnClass(variant, size, typeof cls === 'string' ? cls : undefined)} {...rest}>{children}</a>;
}
