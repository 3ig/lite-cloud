import type { ComponentChildren, ComponentType } from 'preact';
import { useState } from 'preact/hooks';
import {
  File, FileArchive, FileAudio, FileCode, FileImage, FileSpreadsheet, FileText, FileVideo, Folder, Package, Presentation,
} from 'lucide-preact';
import { iconKind, type IconKind, type Typed } from '../lib/format';

type Icon = ComponentType<{ class?: string; strokeWidth?: number }>;

const icons: Record<IconKind, Icon> = {
  dir: Folder, image: FileImage, video: FileVideo, audio: FileAudio, pdf: FileText, archive: FileArchive,
  doc: FileText, sheet: FileSpreadsheet, slides: Presentation, code: FileCode, apk: Package, text: FileText, other: File,
};

export function FileIcon({ entry, class: cls }: { entry: Typed; class?: string }) {
  const I = icons[iconKind(entry)];
  return <I class={cls} />;
}

// Coloured file-type tile with the server thumbnail fading in on top when there is one.
export function Thumb({ entry, src }: { entry: Typed; src?: string | null }) {
  const [state, setState] = useState<'loading' | 'loaded' | 'failed'>('loading');
  const kind = iconKind(entry);
  return (
    <span class={'thumb ' + kind} aria-hidden="true">
      <FileIcon entry={entry} />
      {src && state !== 'failed' && (
        <img src={src} alt="" loading="lazy" decoding="async" class={state === 'loaded' ? 'loaded' : ''}
          onLoad={() => setState('loaded')} onError={() => setState('failed')} />
      )}
    </span>
  );
}

export function Empty({ icon: I, title, children, action }: { icon: Icon; title: string; children?: ComponentChildren; action?: ComponentChildren }) {
  return (
    <div class="empty">
      <span class="empty-icon"><I /></span>
      <p class="empty-title">{title}</p>
      {children && <p class="empty-text">{children}</p>}
      {action}
    </div>
  );
}

export function Switch({ checked, onChange, label, id }: { checked: boolean; onChange: (v: boolean) => void; label: string; id?: string }) {
  return <button type="button" id={id} role="switch" class="switch" aria-checked={checked} aria-label={label} onClick={() => onChange(!checked)} />;
}

export function Segmented<T extends string>({ value, options, onChange, label, iconOnly }: {
  value: T; options: { value: T; label: string; icon?: Icon }[]; onChange: (v: T) => void; label: string; iconOnly?: boolean;
}) {
  return (
    <div class={'segmented' + (iconOnly ? ' icon-only' : '')} role="group" aria-label={label}>
      {options.map(o => {
        const I = o.icon;
        return (
          <button key={o.value} type="button" aria-pressed={o.value === value} aria-label={iconOnly ? o.label : undefined}
            title={iconOnly ? o.label : undefined} onClick={() => onChange(o.value)}>
            {I && <I />}{!iconOnly && o.label}
          </button>
        );
      })}
    </div>
  );
}

export function Skeleton({ width, height, class: cls }: { width?: string; height?: string; class?: string }) {
  return <span class={'skeleton ' + (cls || '')} style={{ display: 'block', width: width || '100%', height: height || '1rem' }} />;
}
