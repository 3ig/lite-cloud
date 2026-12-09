// Turning a drop or a file picker into a list of files with their relative paths,
// so dropped folders upload with their structure.

export interface Picked {
  file: File;
  /** Path relative to the target folder, e.g. "photo.jpg" or "Trip/day 1/photo.jpg". */
  rel: string;
}

export interface PickResult {
  files: Picked[];
  /** Folders to create even if they end up empty, relative to the target. */
  dirs: string[];
}

/** True when a drag carries files from outside the page (not text or a link). */
export const dragHasFiles = (ev: DragEvent) => !!ev.dataTransfer?.types.includes('Files');

/** Files chosen with <input type="file"> (multiple, or webkitdirectory for a folder). */
export function fromInput(list: FileList | null): PickResult {
  const files = [...(list || [])].map(file => ({ file, rel: file.webkitRelativePath || file.name }));
  return { files, dirs: dirsOf(files) };
}

/**
 * Files from a drop. Must be called synchronously in the drop handler: the
 * DataTransfer items stop working once the event is over. Reading folders
 * happens afterwards, asynchronously.
 */
export function fromDrop(dt: DataTransfer): Promise<PickResult> {
  const entries: FileSystemEntry[] = [];
  const loose: File[] = [];
  for (const item of [...dt.items]) {
    if (item.kind !== 'file') continue;
    const entry = item.webkitGetAsEntry?.();
    if (entry) entries.push(entry);
    else { const f = item.getAsFile(); if (f) loose.push(f); }
  }
  if (!entries.length) return Promise.resolve(fromInput(dt.files));
  return (async () => {
    const out: PickResult = { files: loose.map(file => ({ file, rel: file.name })), dirs: [] };
    for (const e of entries) await walk(e, '', out);
    return out;
  })();
}

async function walk(entry: FileSystemEntry, prefix: string, out: PickResult): Promise<void> {
  const rel = prefix + entry.name;
  if (entry.isFile) {
    const file = await new Promise<File | null>(res => (entry as FileSystemFileEntry).file(res, () => res(null)));
    if (file) out.files.push({ file, rel });
    return;
  }
  if (!entry.isDirectory) return;
  out.dirs.push(rel);
  const reader = (entry as FileSystemDirectoryEntry).createReader();
  // readEntries returns at most ~100 entries per call: keep reading until empty.
  for (;;) {
    const batch = await new Promise<FileSystemEntry[]>(res => reader.readEntries(res, () => res([])));
    if (!batch.length) break;
    for (const child of batch) await walk(child, rel + '/', out);
  }
}

function dirsOf(files: Picked[]): string[] {
  const set = new Set<string>();
  for (const { rel } of files) {
    const parts = rel.split('/').slice(0, -1);
    for (let i = 1; i <= parts.length; i++) set.add(parts.slice(0, i).join('/'));
  }
  return [...set];
}

/** Short description of what was picked: "3 files", "Trip (120 files)". */
export function describePick(p: PickResult): string {
  const tops = new Set(p.files.map(f => f.rel.split('/')[0]).concat(p.dirs.map(d => d.split('/')[0])));
  const n = p.files.length;
  const files = n === 1 ? '1 file' : `${n} files`;
  if (tops.size === 1 && p.dirs.length) return `${[...tops][0]} (${files})`;
  return files;
}
