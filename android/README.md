# Android app (not started yet)

Phase 4 of the plan: a Kotlin + Jetpack Compose client (minSdk 26) built against
the server API described in [`../docs/api.md`](../docs/api.md).

Planned: login with server URL + username/password (exchanged for an app token via
`POST /api/auth/token`, kept with the Android Keystore), browse with thumbnails,
photo/video/music/PDF viewing (Media3 ExoPlayer streams with Range and the Bearer
header), chunked background uploads with WorkManager, file management, and share
links handed to the Android share sheet. Signed APKs are built by a GitHub Actions
workflow on version tags.
