# lite-cloud HTTP API

This is the reference for clients (the Android app, scripts). It describes server
version 0.1. Everything here is implemented in `server/internal/server` and covered
by tests in `server_test.go`.

- [Conventions](#conventions)
- [Authentication](#authentication)
- [Server info](#server-info)
- [Files](#files)
- [Uploads (chunked, resumable)](#uploads-chunked-resumable)
- [Trash](#trash)
- [Share links (owner side)](#share-links-owner-side)
- [Public share access](#public-share-access)
- [WebDAV](#webdav)
- [Error codes](#error-codes)

## Conventions

**Base URL.** All paths are relative to the server's base URL, for example
`https://cloud.example.com`. The server may sit behind a reverse proxy; clients only
see the public URL.

**File paths.** A file path is a `/`-separated string relative to the served
folder: `/` is the top folder, `/Photos/2024/img.jpg` a file. A leading slash is
optional and repeated or trailing slashes are ignored. A `..` component, or a NUL
byte, is rejected with `400 invalid_path` (it is never quietly clamped).
Symlinks are followed only while they stay inside the served folder. A path that
would leave it gives `403 forbidden_path`, and such links are left out of listings.
Paths are case-sensitive, like the Linux filesystem underneath.

In query strings, encode paths with normal URL encoding (`?path=%2FPhotos%2Fa%20b.jpg`).

**No index.** The server reads the filesystem on every request. Files added,
changed or removed by other means (Samba, shell) show up on the next request. There
is no change feed, so clients refresh by listing again.

**JSON.** Request bodies are JSON (`Content-Type: application/json`, at most 1 MiB)
unless noted otherwise. The `Content-Type` header is required: a JSON body sent
with any other type is refused with `415 unsupported_media_type` (this stops
cross-site HTML forms from posting to the API). Unknown fields in a request body are an error. Responses
are UTF-8 JSON with `Cache-Control: no-store`. Times are RFC 3339 strings in UTC
(`"2026-12-09T10:21:28Z"`). Entry times have millisecond precision. Sizes are bytes
(64-bit integers).

**Entry object.** Returned for files and folders everywhere:

```json
{
  "name": "img.jpg",
  "path": "/Photos/2024/img.jpg",
  "type": "file",
  "size": 2483112,
  "mtime": "2024-06-01T08:30:12.123Z",
  "mime": "image/jpeg",
  "thumb": true
}
```

| Field | Notes |
|---|---|
| `type` | `"file"` or `"dir"`. Special files (sockets, devices) are never returned. |
| `size` | `0` for folders. |
| `mime` | Guessed from the extension. Files only; `application/octet-stream` if unknown. |
| `thumb` | `true` if `GET /api/fs/thumb` may return a thumbnail (images, plus video, audio cover art and HEIC when the server has ffmpeg). Generation can still fail; the thumbnail endpoint then answers 404. Present in listings, stat and search results. Not present in `entry` objects inside upload, move or mkdir responses. |

**Errors.** Every error response from `/api/...` and the `/s/<token>/...` JSON
endpoints has this shape:

```json
{"error": {"code": "not_found", "message": "not found"}}
```

Clients should branch on `code` (stable, see [Error codes](#error-codes)), not on
`message` (for humans, may change). Some errors add more fields next to `error`
(noted where they happen).

## Authentication

There are two kinds of credentials:

| Kind | How it's sent | Lifetime | Used by |
|---|---|---|---|
| **App token** | `Authorization: Bearer lc_…` | Until revoked | The Android app, scripts, WebDAV password |
| **Session** | `lc_session` cookie (HttpOnly) | 30 days | The web UI |

Tokens are opaque strings starting with `lc_` (about 46 characters). Only their
SHA-256 hash is stored on the server, so a token is shown **once**, when it is
created. If a request carries an `Authorization` header, the cookie is ignored.

Requests authenticated **by cookie** that change state (anything except GET, HEAD,
OPTIONS) must also send the header `X-LC-CSRF: 1`, or they fail with
`403 csrf`. Bearer-token requests don't need it.

A missing, wrong, expired or revoked credential gives `401 unauthorized`. The app
should then send the user back to its login screen.

### Login rate limit

Failed logins are counted per client IP and per username. After **10 failures in
15 minutes from one IP**, or **50 failures in 15 minutes for one username** (from
any IPs), further attempts get `429 too_many_requests` with a `Retry-After`
header (seconds), even with the right password, until the window ends. The
higher per-username limit only slows guessing spread over many addresses, so
one attacker can't lock a user out. A successful login clears the per-username
counter.

### `POST /api/auth/token` — log in and get an app token (apps)

No authentication. Request:

```json
{"username": "alice", "password": "…", "name": "Pixel 8"}
```

`name` is a label shown in the token list (optional, default `"app"`, max 100
characters). Response `201`:

```json
{
  "token": "lc_3xQ…",
  "info": {"id": 7, "kind": "app", "name": "Pixel 8", "created_at": "…", "last_used_at": null, "expires_at": null},
  "user": {"id": 1, "username": "alice", "created_at": "…"}
}
```

Errors: `401 invalid_credentials`, `429 too_many_requests`, `400 bad_request`.

### `POST /api/auth/login` — log in with a cookie session (web UI)

Same request body as above (`name` is ignored). Response `200` with
`{"user": {…}}` and a `Set-Cookie: lc_session=…; Path=/; HttpOnly; SameSite=Lax`
(plus `Secure` when the base URL is HTTPS).

### `POST /api/auth/logout`

Revokes the credential used for this request: the session cookie, or the Bearer
token itself (an app's "sign out"). Response `204`.

### `GET /api/me`

Response `200`:

```json
{
  "user": {"id": 1, "username": "alice", "created_at": "…"},
  "auth": "app",
  "server": { …same as GET /api/info… }
}
```

`auth` is `"app"` or `"session"`. Apps can call this at start-up to check that the
stored token still works.

### `POST /api/auth/password`

```json
{"current": "old password", "new": "new password (8–72 bytes)"}
```

Response `204`. Signs out **all web sessions**, including the current one if it
is a session. App tokens stay valid. Errors: `401 invalid_credentials` (wrong
`current`, counts towards the rate limit), `400 weak_password`.

### App tokens

- `GET /api/auth/tokens` → `{"tokens": [{"id", "kind", "name", "created_at", "last_used_at", "expires_at", "current"}]}`.
  `current` is true for the token making the request. `last_used_at` is updated at
  most every 5 minutes.
- `POST /api/auth/tokens` with `{"name": "laptop"}` → `201`, same body as
  `POST /api/auth/token`. Needs an existing login, so no password.
- `DELETE /api/auth/tokens/{id}` → `204`, or `404 not_found`. The token stops
  working right away.

## Server info

### `GET /api/info`

No authentication. Use it to check that a URL entered by the user is a lite-cloud
server.

```json
{
  "name": "lite-cloud",
  "accent": "default",
  "version": "0.1.0",
  "base_url": "https://cloud.example.com",
  "webdav": true,
  "video_thumbnails": true,
  "chunk_size": 33554432,
  "max_chunk_size": 67108864,
  "trash_days": 30
}
```

`name` is the instance name (`"lite-cloud"` unless it was changed), for apps to
show. `accent` is the primary colour: `"default"`, a preset (`blue`, `violet`,
`rose`, `red`, `orange`, `yellow`, `green`, `teal`) or a `"#rrggbb"` colour.

`GET /healthz` returns `200 ok` (plain text) for monitoring.

### `PUT /api/settings/branding`

```json
{"name": "Smith Family Cloud", "accent": "teal"}
```

Changes the instance name and primary colour for everyone, including the sign-in
page and share pages. Any signed-in user can change them. Both fields are
optional; an empty string resets that field to its default. The name has at most
40 characters. Response `200`: `{"name", "accent"}`. Error: `400 bad_request`.

`GET /brand.css` (no authentication) is the matching stylesheet. Every page loads
it after `app.css`.

### Installable web app (PWA)

These routes need no authentication and are used by browsers, not by API clients.

- `GET /manifest.webmanifest`: the web app manifest (`application/manifest+json`),
  linked from the web UI's page. `name` is the instance name, `short_name` its first
  12 characters, `theme_color` the accent as `#rrggbb`. It lists the icons under
  `/static/` and a `share_target`, so an installed app shows up in Android's share
  sheet.
- `GET /sw.js`: the service worker, scope `/`. It caches no API responses or
  files. Its only job is the share target below.
- `POST /share-target` (`multipart/form-data`, files in the `files` field): where
  the share sheet sends shared files. The service worker answers it in the browser:
  it keeps the files and opens `/?share-target=1`, where the app asks which folder
  to upload them into, then uploads them with the normal chunked uploads. If the
  POST reaches the server (no service worker installed yet), the server answers
  `303` to `/?share-target=failed` and the app says the share didn't arrive.

### `GET /api/update`

Whether a newer server release exists. The server asks GitHub once a day (first
check a minute after start) unless `update_check = false` or it is a development
build. It never installs anything. Response `200`:

```json
{
  "enabled": true,
  "current": "v0.1.0",
  "latest": "v0.2.0",
  "available": true,
  "url": "https://github.com/3ig/lite-cloud/releases/tag/server-v0.2.0",
  "checked_at": "2026-12-09T13:05:00Z"
}
```

`latest`, `url` and `checked_at` are `null` until the first successful check.
Drafts and pre-releases are never offered.

## Files

All endpoints need authentication. Every user of the server sees the same served
folder.

### `GET /api/fs/list?path=/Photos`

Lists a folder. Response `200`:

```json
{
  "path": "/Photos",
  "entry": { …entry for the folder itself; at "/" its name is "" … },
  "entries": [ …entry objects… ]
}
```

Entries come sorted with folders first, then by name, case-insensitively. Hidden
files (names starting with `.`) are included; clients decide whether to show them.
Errors: `404 not_found`, `400 not_a_directory`, `400 invalid_path`,
`403 forbidden_path`.

### `GET /api/fs/stat?path=/Photos/img.jpg`

Response `200`: one entry object.

### `POST /api/fs/mkdir`

```json
{"path": "/Photos/2025", "parents": false}
```

With `parents: true` missing parent folders are created too, and an existing folder
is not an error. Response `201`: the entry. Errors: `409 exists`,
`404 not_found` (parent missing, without `parents`), `400 invalid_path`.

### `POST /api/fs/move` — rename or move

```json
{"from": "/Photos/img.jpg", "to": "/Archive/img-old.jpg", "overwrite": false}
```

Renames and moves are the same operation: `to` is the full new path, so to move into
a folder, append the name. The destination's parent folder must exist. Response
`200`: the entry at its new path.

- If `to` exists → `409 exists`, unless `overwrite` is true **and** both are
  files, in which case the destination is replaced atomically. A folder is never
  replaced.
- Moving a folder into itself, moving `/`, or `from == to` → `400 invalid_path`.
- `404 not_found` if `from` doesn't exist.

### `POST /api/fs/delete`

```json
{"path": "/Photos/img.jpg"}
```

or several at once:

```json
{"paths": ["/a.txt", "/b.txt"]}
```

Moves the items to the trash (not inside the served folder, so not visible over
Samba). Folders go in whole. Response `200`:

```json
{"trashed": [ …trash items, see Trash… ]}
```

With several paths, deletion stops at the first failure and the response is
`207` with the items trashed so far plus an error:
`{"trashed": […], "error": {"code": "partial_failure", "message": "/b.txt: not found"}}`.
Deleting `/` → `400 invalid_path`.

### `GET /api/fs/download?path=/Videos/a.mp4[&inline=1]`

Streams the file. This is the endpoint for viewing, playing and downloading.

- **Range requests work** (`Range: bytes=…` → `206 Partial Content` with
  `Content-Range`, unsatisfiable → `416`), as do `HEAD`, `If-Range`,
  `If-Modified-Since` and `If-None-Match`. Media players (ExoPlayer, `<video>`)
  can seek.
- `Accept-Ranges: bytes`, `Content-Length`, `Last-Modified` and a strong
  `ETag` (`"<size hex>-<mtime ns hex>"`) are always sent.
- `Content-Type` comes from the file extension.
- `Content-Disposition: attachment; filename="…"`, or `inline` with `inline=1`.
  Non-ASCII names use RFC 2231 (`filename*=utf-8''…`).
- Responses carry `Content-Security-Policy: sandbox …` (except PDFs), so an
  HTML or SVG file opened in a browser cannot run scripts on the server's origin.

Errors: `404`, `400 is_a_directory` (use `/api/fs/zip`), `403 forbidden_path`.

### `GET /api/fs/thumb?path=/Photos/img.jpg&size=256`

Returns a JPEG thumbnail that fits in `size`×`size` and keeps the aspect ratio.
`size` is rounded up to one of `64, 128, 256, 512, 1024` (default 256). Thumbnails
are made the first time they're asked for (this can take a second or two for a
large photo or a video) and cached on the server. A file's thumbnail changes when
its size or mtime changes.

- Images (JPEG, PNG, GIF, WebP, BMP, TIFF) work always; EXIF orientation is applied.
- Video (frame at 3 s, or the first frame), audio cover art and HEIC/HEIF/AVIF
  need ffmpeg on the server (`video_thumbnails` in `/api/info`).

Response headers: `Content-Type: image/jpeg`, `Cache-Control: private, max-age=86400`,
`ETag`. Errors: `404 no_thumbnail` (no thumbnail for this file type, or generating it
failed), `404 not_found`.

### `GET /api/fs/zip?path=/Photos/2024`

Streams a zip of the folder and everything under it. The entries sit under a top
folder named after the requested folder (`files` for `/`). Already-compressed
formats (JPEG, MP4, ZIP…) are stored without compression, others are deflated.
Zip64 is used automatically for large archives. The size is not known in advance,
so there is no `Content-Length`. If the server hits an error midway, it drops the
connection instead of finishing a truncated archive. Errors before streaming
starts: `404`, `400 not_a_directory`.

### `GET /api/fs/usage`

How full the disk holding the served folder is, in bytes. Response `200`:

```json
{"total": 500107862016, "used": 120034537472, "free": 354975449088}
```

It describes the whole filesystem, so other data on the same disk counts as
`used`, and so does the trash. `free` is the space lite-cloud can still write;
it leaves out blocks the filesystem reserves for root, so `used + free` can be
less than `total`.

### `GET /api/fs/search?path=/&q=holiday%20beach[&limit=500]`

Walks the folder tree under `path` and returns entries whose **name** contains every
whitespace-separated word of `q` (case-insensitive substring match, no content
search). Folders match too. `limit` defaults to 500, maximum 5000.

The response is streamed as **NDJSON** (`Content-Type: application/x-ndjson`), one
JSON object per line, as matches are found:

```
{"entry":{"name":"Holiday 2024","path":"/Photos/Holiday 2024","type":"dir",…}}
{"entry":{"name":"holiday-beach.jpg","path":"/Photos/Holiday 2024/holiday-beach.jpg",…}}
{"done":true,"count":2,"truncated":false}
```

The last line always has `"done": true`. `truncated` is true when `limit` was
reached. If the walk failed partway, the last line also has `"error": "…"`. Closing
the connection cancels the search on the server. A big tree takes a while, so read
line by line and show results as they arrive. Errors before streaming starts:
`400 bad_request` (empty `q`), `404`, `400 not_a_directory`.

## Uploads (chunked, resumable)

Uploads go in chunks to a temporary file outside the served folder. When the last
byte arrives, the file is moved into place with one atomic rename, so other clients
(and Samba) never see a half-written file. An upload survives dropped connections
and server restarts, and can be resumed for **7 days** after its last chunk.

### Flow

1. `POST /api/uploads` with the target path and total size → get `id`,
   `offset` (0) and `chunk_size` (32 MiB).
2. Repeat: `PUT /api/uploads/{id}` with header `Upload-Offset: <offset>` and the next
   bytes as the body (usually `chunk_size` bytes, fewer for the last chunk). The
   response contains the new `offset`.
3. The response to the chunk that reaches `size` has `"done": true` and the final
   `entry`.

To **resume** (after a network error, app restart, or a timeout with no reply):
`GET /api/uploads/{id}`, then continue from the returned `offset`. A chunk is
all-or-nothing. If its body is cut off, the server throws away the partial bytes
and `offset` stays at the start of that chunk, so resending the same chunk is always
right. The app should keep `id` (with the source URI and size) in persistent storage
until the upload is done.

### Upload object

```json
{
  "id": "b793eb173ce3dbb6cb833d00bbc4319f",
  "path": "/Videos/big.mp4",
  "size": 314572800,
  "offset": 100663296,
  "chunk_size": 33554432,
  "overwrite": false,
  "mtime": "2024-01-02T03:04:05Z",
  "created_at": "…",
  "updated_at": "…",
  "done": false,
  "entry": null
}
```

`mtime` appears only if it was given. `entry` (an entry object) appears once
`done` is true.

### `POST /api/uploads`

```json
{"path": "/Videos/big.mp4", "size": 314572800, "overwrite": false, "mtime": "2024-01-02T03:04:05Z"}
```

| Field | |
|---|---|
| `path` | Required. Full target path. Its parent folder must exist. |
| `size` | Required. Total bytes, `>= 0`. A `0` size upload finishes immediately (`done: true`). |
| `overwrite` | Optional. Replace an existing file at `path`. |
| `mtime` | Optional. Modification time to set on the finished file (for example the photo's original date). |

Response `201`: upload object. Errors: `409 exists` (target exists and
`overwrite` is false, or the target is a folder), `409 parent_missing`,
`400 not_a_directory` (parent is a file), `507 insufficient_storage` (`size` is more
than the free space), `400 invalid_path`, `403 forbidden_path`.

### `PUT /api/uploads/{id}`

Headers:

| Header | |
|---|---|
| `Upload-Offset` | Required. Must equal the upload's current `offset`. (A `?offset=` query parameter works as well.) |
| `Content-Length` | Required (no `Transfer-Encoding: chunked`, or you get `411 length_required`). At most 64 MiB (`max_chunk_size`), and `offset + length <= size`. |
| `Upload-Checksum-SHA256` | Optional. Hex SHA-256 of this chunk's bytes. On mismatch the chunk is thrown away (`400 checksum_mismatch`). |
| `Content-Type` | Ignored. Use `application/octet-stream`. |

The body is the raw bytes. Response `200`: the upload object with the new `offset`
(and `done`/`entry` after the last chunk).

Errors:

| Status / code | Meaning | Client action |
|---|---|---|
| `409 offset_mismatch` | `Upload-Offset` is not the current offset. The body also has `"upload": {…}` with the real offset. | Continue from `upload.offset`. |
| `409 upload_done` | Already complete. Body has `"upload"`. | Treat as success. |
| `409 upload_busy` | Another request is writing to this upload right now (for example a retry while the first attempt is still running). | Wait a moment, `GET` the upload, continue. |
| `400 incomplete_chunk` | The body ended before `Content-Length` bytes arrived. | Resend the chunk. |
| `400 checksum_mismatch` | | Resend the chunk. |
| `413 chunk_too_large` | Over 64 MiB, or past `size`. | Bug in the client. |
| `404 not_found` | Unknown id (expired after 7 days, cancelled, or another user's). | Start a new upload. |
| `409 exists` / `409 parent_missing` | All bytes arrived, but moving the file into place failed (a file appeared at the target meanwhile, or the folder was removed). The body has `"upload"` with `offset == size` and `done: false`. | Fix it (ask the user), then `POST …/complete`. |

### `GET /api/uploads/{id}`

Response `200`: the upload object. Finished uploads stay queryable for 24 hours,
so a client that lost the reply to its last chunk can find out it succeeded.

### `GET /api/uploads`

Unfinished uploads of the current user: `{"uploads": [ …upload objects… ]}`.

### `POST /api/uploads/{id}/complete`

Body (optional): `{"overwrite": true}`. Retries moving a fully received upload into
place (after `409 exists` / `parent_missing`). Response `200` with `done: true`.
`409 offset_mismatch` (with `"upload"`) if bytes are still missing.

### `DELETE /api/uploads/{id}`

Cancels and deletes the partial data. Response `204`.

### Example (curl)

```bash
ID=$(curl -s -X POST "$BASE/api/uploads" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"path":"/Videos/big.mp4","size":314572800}' | jq -r .id)
# first 32 MiB
dd if=big.mp4 bs=1M count=32 skip=0 2>/dev/null | curl -s -X PUT "$BASE/api/uploads/$ID" \
  -H "Authorization: Bearer $TOKEN" -H "Upload-Offset: 0" --data-binary @-
```

## Trash

Deleted items are kept for `trash_days` (default 30) days, then removed for good
by an hourly cleanup.

**Trash item:**

```json
{
  "id": "20261209T102430-1a2b3c4d",
  "name": "img.jpg",
  "path": "/Photos/img.jpg",
  "type": "file",
  "size": 2483112,
  "deleted_at": "2026-12-09T10:24:30Z",
  "expires_at": "2027-01-08T10:24:30Z"
}
```

`path` is where the item was. `size` is `0` for folders.

- `GET /api/trash` → `{"items": [ …newest first… ], "retention_days": 30}`
- `POST /api/trash/{id}/restore`, body optional: `{"to": "/Photos/img (restored).jpg"}`.
  Without `to` the item goes back to its original path. Missing parent folders are
  recreated. Response `200`: the restored entry. `409 exists` if something is at the
  target already, so offer a new name and pass it as `to`.
- `DELETE /api/trash/{id}` → `204`. Deletes the item for good.
- `DELETE /api/trash` → `204`. Empties the trash.

## Share links (owner side)

A share link gives read-only access, without logging in, to one file or one folder
(and everything under it). The token is 128 bits of randomness (22 URL-safe
characters). A link can have an expiry time and a password.

**Share object:**

```json
{
  "token": "VFZb8oCzKUhwP-EnjUQb6g",
  "url": "https://cloud.example.com/s/VFZb8oCzKUhwP-EnjUQb6g",
  "path": "/Videos",
  "name": "Videos",
  "is_dir": true,
  "has_password": false,
  "expires_at": "2026-12-16T10:22:26Z",
  "expired": false,
  "created_at": "2026-12-09T10:22:18Z",
  "downloads": 0
}
```

`expires_at` is `null` for links that never expire. `downloads` counts file
downloads that start at byte 0, plus zip downloads.

A share stores the **path**. If the file or folder is renamed, moved or deleted, the
link stops working (404) until something exists at that path again.

- `POST /api/shares`

  ```json
  {"path": "/Videos", "expires_in": 604800, "password": "optional"}
  ```

  Give the expiry either as `expires_in` (seconds from now) or as `expires_at`
  (RFC 3339 time). Leave both out for a link that never expires. An expiry in
  the past → `400 bad_request`. `password` is optional (at most 72 bytes); an empty
  string means no password. Response `201`: share object. `404` if the path doesn't
  exist.
- `GET /api/shares[?path=/Videos]` → `{"shares": [ …newest first… ]}`, optionally
  only the links for one exact path.
- `DELETE /api/shares/{token}` → `204`. The link stops working right away.

There is no edit: to change expiry or password, create a new link and revoke the
old one.

## Public share access

No authentication. `{token}` is the share token. All of these return
`404 not_found` for unknown or revoked tokens and `410 share_expired` once the link
has expired.

Inside a share, `path` parameters are **relative to the shared folder**: `/` is
the shared folder itself. The server opens the shared folder as its own confined
root, so `..` and symlinks cannot reach anything outside the share, even elsewhere
in the served folder. For a **file** share, the only valid path is `/` (or none),
meaning the file.

| Endpoint | |
|---|---|
| `GET /s/{token}` | HTML page (the web UI's share viewer). Status 200, 404 or 410. Has Open Graph tags, so chat and social apps show a card with the item's name, type and size. |
| `GET /s/{token}/preview` | The picture for that card: a JPEG thumbnail of the shared file (or of a picture in the shared folder), otherwise the app icon (PNG). |
| `GET /s/{token}/info` | `{"type": "file"\|"dir", "has_password": bool, "unlocked": bool, "expires_at": …, "entry": {…}}`. `entry` (name = shared item's name, path = `/`) is only present when unlocked. |
| `POST /s/{token}/unlock` | Body `{"password": "…"}`. `204` sets an HttpOnly cookie, valid for 24 h (or until the link expires) and only for `/s/{token}`. Wrong password → `401 invalid_password`. 10 failures per IP in 15 minutes → `429`. |
| `GET /s/{token}/list?path=/sub` | Folder shares only. `{"path": "/sub", "entries": [ …entry objects, paths relative to the share… ]}`. |
| `GET /s/{token}/file?path=/sub/a.mp4[&inline=1]` | Like `/api/fs/download`: Range, HEAD and headers all the same. |
| `GET /s/{token}/thumb?path=…&size=256` | Like `/api/fs/thumb`. |
| `GET /s/{token}/zip?path=/sub` | Folder shares only. Like `/api/fs/zip`. At `/` the zip is named after the shared folder. |

For a password-protected link, every endpoint except `/s/{token}`, `/info`,
`/preview` and `/unlock` answers `401 share_locked` until the unlock cookie is
present. The card of a protected link never shows the item's name or picture,
only that the link needs a password.

## WebDAV

`/dav/` serves the same folder over WebDAV (class 1 and 2, with in-memory locks),
for mounting on a computer:

- URL: `https://cloud.example.com/dav/`
- Auth: HTTP Basic with the username and either the password or an app token
  (recommended, because it can be revoked). A Bearer app token works too. Cookies
  are not accepted here.
- `DELETE` moves items to the trash, like the API.
- Failed Basic logins count towards the login rate limit. Successful ones are cached
  for 5 minutes (changing the password or revoking a token clears the cache).
- `PUT` over WebDAV writes the file in place, not atomically.

## Error codes

| HTTP | `code` | Meaning |
|---|---|---|
| 400 | `bad_request` | Malformed JSON, missing field, bad value |
| 400 | `invalid_path` | `..` or NUL in a path, or an operation that makes no sense on that path (delete `/`, move into itself) |
| 400 | `not_a_directory` | Folder operation on a file |
| 400 | `is_a_directory` | File operation on a folder |
| 400 | `incomplete_chunk` | Upload chunk body shorter than `Content-Length` |
| 400 | `checksum_mismatch` | Upload chunk SHA-256 mismatch |
| 400 | `weak_password` | New password shorter than 8 characters |
| 401 | `unauthorized` | No valid credential |
| 401 | `invalid_credentials` | Wrong username or password |
| 415 | `unsupported_media_type` | Request body without `Content-Type: application/json` |
| 401 | `share_locked` | Share link needs its password (`/s/{token}/unlock`) |
| 401 | `invalid_password` | Wrong share link password |
| 403 | `csrf` | Cookie-authenticated change without `X-LC-CSRF` |
| 403 | `forbidden_path` | Path leads outside the served folder (symlink) |
| 403 | `permission_denied` | The server's OS user can't read or write the file |
| 404 | `not_found` | No such file, folder, upload, token, share or endpoint |
| 404 | `no_thumbnail` | No thumbnail for this file |
| 405 | `method_not_allowed` | Wrong HTTP method for an `/api/` endpoint (`Allow` header lists the right ones). Under `/s/` the body is plain text. |
| 409 | `exists` | Target already exists |
| 409 | `parent_missing` | Target folder of an upload doesn't exist |
| 409 | `offset_mismatch` | Wrong `Upload-Offset` (body has `upload`) |
| 409 | `upload_busy` | Concurrent write to the same upload |
| 409 | `upload_done` | Upload already complete (body has `upload`) |
| 410 | `share_expired` | Share link expired |
| 411 | `length_required` | Upload chunk without `Content-Length` |
| 413 | `chunk_too_large` | Upload chunk over 64 MiB or past the declared size |
| 413 | `payload_too_large` | JSON body over 1 MiB |
| 429 | `too_many_requests` | Rate limited, see `Retry-After` |
| 500 | `internal` | Server bug or I/O error (logged on the server) |
| 500 | `trash_cross_device` | Server misconfiguration: trash on another filesystem |
| 507 | `insufficient_storage` | Not enough free space for the upload |
| 207 | `partial_failure` | Multi-path delete stopped partway |
