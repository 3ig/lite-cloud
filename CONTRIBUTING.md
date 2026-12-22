# Contributing

Thanks for your interest in lite-cloud! Bug reports, fixes and small improvements
are welcome.

lite-cloud deliberately stays small: one binary, one folder, no file index and no
database beyond users, tokens and share links. Before starting on a larger feature,
please open an issue to talk it through, so your work fits the project.

## Development

```bash
cd server
go test ./...          # the video thumbnail test needs ffmpeg, else it's skipped
go vet ./...
```

The web UI (Preact + TypeScript) lives in `server/ui`. Its bundles are committed,
so after changing anything in `server/ui/src`:

```bash
cd server/ui
npm ci
npm run check          # type check
npm run build          # commit the rebuilt bundles together with the sources
```

CI runs the Go tests, the type check, and checks that the committed bundles match
the sources. See [server/README.md](server/README.md) for the code layout and the
[API reference](docs/api.md).

## Pull requests

- One topic per pull request, with tests for server changes.
- Keep the page CSP intact: no inline scripts or `<style>` elements.
- Run `gofmt` and the commands above before pushing.

## Releases

Pushing a tag `server-vX.Y.Z` builds static linux/amd64 and linux/arm64 binaries,
attaches them to a GitHub release, and publishes the image `ghcr.io/3ig/lite-cloud`
with the tags `X.Y.Z`, `X.Y` and `latest`
([server-release.yml](.github/workflows/server-release.yml)).

## Security

Security issues: see [SECURITY.md](SECURITY.md) instead.
