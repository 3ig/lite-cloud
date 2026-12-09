# lite-cloud server

Go (see `go.mod` for the version), no cgo: `CGO_ENABLED=0` gives one static binary.
SQLite uses the pure-Go `modernc.org/sqlite` driver.

```bash
go test ./...                     # unit + HTTP tests (the video thumbnail test needs ffmpeg, else skipped)
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w \
  -X github.com/3ig/lite-cloud/server/internal/server.Version=v0.1.0" -o lite-cloud ./cmd/lite-cloud
```

## Commands

```
lite-cloud [-config FILE] serve
lite-cloud [-config FILE] user add <name>      # password from the terminal, or stdin
lite-cloud [-config FILE] user passwd <name>   # also signs out web sessions
lite-cloud [-config FILE] user list
lite-cloud [-config FILE] user delete <name>
lite-cloud version
```

The config path defaults to `/etc/lite-cloud/config.toml` (or `$LITE_CLOUD_CONFIG`).
All keys are documented in [`../deploy/config.example.toml`](../deploy/config.example.toml);
each can also be set with a `LITE_CLOUD_<KEY>` environment variable, which wins over
the file (the file may then be left out). Install guides are in [`../docs`](../docs).

## Layout

| Package | |
|---|---|
| `cmd/lite-cloud` | CLI and HTTP server startup |
| `internal/config` | TOML config loading and validation |
| `internal/files` | Filesystem layer over `os.Root`: list, stat, move, search, trash, chunked uploads |
| `internal/store` | SQLite: users (bcrypt), tokens (SHA-256 hashed), share links |
| `internal/thumbs` | Thumbnail generation and cache |
| `internal/server` | HTTP handlers, auth, share links, WebDAV, embedded web UI (`web/`) |
| `ui` | Web UI sources (TypeScript), built into `internal/server/web/static/` |

## Web UI

The web UI is [Preact](https://preactjs.com) + TypeScript in [`ui/src`](ui/src), styled
after shadcn/ui (its zinc tokens, radii and focus rings, written as plain CSS: no
Tailwind, no React). It has a light and a dark theme plus "follow the system".
esbuild bundles it into `internal/server/web/static/`:

| Source | Output | |
|---|---|---|
| `src/app.tsx` | `app.js` | the signed-in app (`index.html`) |
| `src/share.tsx` | `share.js` | the public share page (`share.html`) |
| `src/theme.ts` | `theme.js` | tiny script in `<head>` that sets the theme before the first paint |
| `src/app.css` | `app.css` | all styles, both pages |

```
src/lib/   API client, types, formatting, theme
src/ui/    design-system pieces: Button, Dialog (bottom sheet on phones), Menu
           (action sheet on phones), Toast, layers (focus trap, Escape), Viewer
src/app/   the app: state (signals), Shell, Files/Search/Shares/Trash/Settings views,
           file actions, uploads
```

The bundles are **committed**, so building the Go binary never needs Node. After
changing anything in `ui/src`:

```bash
cd ui
npm ci               # once
npm run check        # type check (tsc, strict)
npm run build        # rebuild the bundles, then commit them with the sources
npm run watch        # or rebuild on every save while working on the UI
```

CI fails if the committed bundles don't match the sources. Everything runs under the
page CSP (`script-src 'self'; style-src 'self'`): no inline scripts or `<style>`
elements; dynamic styles are set through the DOM (`element.style`).

## Design notes

- **Path safety.** API paths are cleaned (`..` is rejected, not clamped) and opened
  through `os.Root`, which refuses symlinks that point outside the root. Moves into
  and out of the data root (trash, finished uploads) use `renameat(2)` on directory
  file descriptors that were opened through the root, so no outside path is ever
  resolved by name. A folder share opens the shared folder as its own `os.Root`.
- **Uploads** live in `upload_dir` as `<id>.part` + `<id>.json` (no database). A chunk
  is written, fsynced, then the offset is committed. A cut-off chunk is truncated
  away, so the offset only moves by whole chunks.
- **ffmpeg** gets the already opened file as `/dev/fd/3` and never sees a path.
- **Web UI** is Preact + TypeScript compiled to one script per page, with a strict
  CSP (no inline scripts or styles, no `eval`). Served files
  get a `sandbox` CSP so HTML files can't run scripts on the server's origin.
