// Shapes of the JSON the server sends. docs/api.md is the reference.

export interface Entry {
  name: string;
  path: string;
  type: 'file' | 'dir';
  size: number;
  mtime: string;
  mime?: string;
  thumb?: boolean;
}

export interface User {
  id: number;
  username: string;
  created_at: string;
}

export interface ServerInfo {
  name: string;
  accent: string;
  version: string;
  base_url: string;
  webdav: boolean;
  video_thumbnails: boolean;
  chunk_size: number;
  max_chunk_size: number;
  trash_days: number;
}

// GET /api/fs/usage: the disk holding the served folder, in bytes.
export interface DiskUsage {
  total: number;
  used: number;
  free: number;
}

// GET /api/update
export interface UpdateStatus {
  enabled: boolean;
  current: string;
  latest: string | null;
  available: boolean;
  url: string | null;
  checked_at: string | null;
}

export interface Me {
  user: User;
  auth: 'app' | 'session';
  server: ServerInfo;
}

export interface ListResponse {
  path: string;
  entry?: Entry;
  entries: Entry[];
}

export interface TokenInfo {
  id: number;
  kind: string;
  name: string;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  current?: boolean;
}

export interface NewToken {
  token: string;
  info: TokenInfo;
  user: User;
}

export interface Share {
  token: string;
  url: string;
  path: string;
  name: string;
  is_dir: boolean;
  has_password: boolean;
  expires_at: string | null;
  expired: boolean;
  created_at: string;
  downloads: number;
}

export interface TrashItem {
  id: string;
  name: string;
  path: string;
  type: 'file' | 'dir';
  size: number;
  deleted_at: string;
  expires_at: string;
}

export interface Upload {
  id: string;
  path: string;
  size: number;
  offset: number;
  chunk_size: number;
  overwrite: boolean;
  mtime?: string;
  created_at: string;
  updated_at: string;
  done: boolean;
  entry: Entry | null;
}

// One line of the NDJSON stream from /api/fs/search.
export type SearchLine =
  | { entry: Entry; done?: undefined }
  | { done: true; count: number; truncated: boolean; error?: string; entry?: undefined };

// /s/{token}/info
export interface ShareInfo {
  type: 'file' | 'dir';
  has_password: boolean;
  unlocked: boolean;
  expires_at: string | null;
  entry?: Entry;
}

// Error body of every /api/ error response, plus extra fields some errors add.
export interface ErrorBody {
  error?: { code?: string; message?: string };
  upload?: Upload;
}
