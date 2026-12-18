// Package server is the HTTP layer: JSON API, downloads, uploads, share
// links, WebDAV and the embedded web UI.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/3ig/lite-cloud/server/internal/config"
	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/store"
	"github.com/3ig/lite-cloud/server/internal/thumbs"
)

// Version is set at build time with -ldflags "-X ...server.Version=v1.2.3".
var Version = "dev"

type Server struct {
	cfg     *config.Config
	store   *store.Store
	fs      *files.FS
	uploads *files.Uploads
	thumbs  *thumbs.Generator
	log     *slog.Logger

	loginLimit *limiter // failed logins per client address
	userLimit  *limiter // failed logins per username, from any address
	shareLimit *limiter
	tokens     *tokenCache
	davAuth    *davAuthCache
	shareKey   []byte
	brand      brandState
	update     updateState
	handler    http.Handler

	// now is replaceable in tests.
	now func() time.Time
}

// New wires everything together. The caller owns st and fsys.
func New(cfg *config.Config, st *store.Store, fsys *files.FS, log *slog.Logger) (*Server, error) {
	key, err := st.Secret("share-cookie")
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg: cfg, store: st, fs: fsys, uploads: files.NewUploads(fsys),
		thumbs: thumbs.New(cfg.CacheDir, cfg.FFmpeg), log: log,
		loginLimit: newLimiter(10, 15*time.Minute),
		// Much higher than per address: it only has to slow guessing spread
		// over many addresses, and a low value would let anyone lock a user
		// out of the web UI with a few wrong passwords.
		userLimit:  newLimiter(50, 15*time.Minute),
		shareLimit: newLimiter(10, 15*time.Minute),
		tokens:     newTokenCache(), davAuth: newDavAuthCache(),
		shareKey: key, now: time.Now,
	}
	s.update.url = releasesURL
	s.update.client = &http.Client{Timeout: 30 * time.Second}
	if err := s.loadBranding(); err != nil {
		return nil, err
	}
	s.handler = s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// FFmpeg reports the ffmpeg binary used for thumbnails ("" if none).
func (s *Server) FFmpeg() string { return s.thumbs.FFmpeg() }

// Janitor purges old trash, stale uploads and expired sessions until ctx ends.
func (s *Server) Janitor(ctx context.Context) {
	run := func() {
		now := s.now()
		if err := s.fs.PurgeOldTrash(now); err != nil {
			s.log.Warn("trash purge", "err", err)
		}
		s.uploads.Cleanup(now)
		if err := s.store.PurgeExpired(); err != nil {
			s.log.Warn("token purge", "err", err)
		}
		s.loginLimit.gc()
		s.userLimit.gc()
		s.shareLimit.gc()
	}
	run()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	// Public
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.Handle("GET /static/", staticHandler())
	mux.HandleFunc("GET /brand.css", s.handleBrandCSS)
	mux.HandleFunc("GET /manifest.webmanifest", s.handleManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("POST /share-target", s.handleShareTarget)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/token", s.handleTokenLogin)

	// Authenticated
	a := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.requireAuth(h)) }
	a("POST /api/auth/logout", s.handleLogout)
	a("GET /api/me", s.handleMe)
	a("POST /api/auth/password", s.handleChangePassword)
	a("GET /api/auth/tokens", s.handleListTokens)
	a("POST /api/auth/tokens", s.handleCreateToken)
	a("DELETE /api/auth/tokens/{id}", s.handleDeleteToken)
	a("PUT /api/settings/branding", s.handleSetBranding)
	a("GET /api/update", s.handleUpdate)

	a("GET /api/fs/list", s.handleList)
	a("GET /api/fs/stat", s.handleStat)
	a("POST /api/fs/mkdir", s.handleMkdir)
	a("POST /api/fs/move", s.handleMove)
	a("POST /api/fs/delete", s.handleDelete)
	a("GET /api/fs/download", s.handleDownload)
	a("GET /api/fs/thumb", s.handleThumb)
	a("GET /api/fs/zip", s.handleZip)
	a("GET /api/fs/search", s.handleSearch)
	a("GET /api/fs/usage", s.handleUsage)

	a("POST /api/uploads", s.handleUploadCreate)
	a("GET /api/uploads", s.handleUploadList)
	a("GET /api/uploads/{id}", s.handleUploadGet)
	a("PUT /api/uploads/{id}", s.handleUploadChunk)
	a("POST /api/uploads/{id}/complete", s.handleUploadComplete)
	a("DELETE /api/uploads/{id}", s.handleUploadCancel)

	a("GET /api/trash", s.handleTrashList)
	a("POST /api/trash/{id}/restore", s.handleTrashRestore)
	a("DELETE /api/trash/{id}", s.handleTrashPurge)
	a("DELETE /api/trash", s.handleTrashEmpty)

	a("GET /api/shares", s.handleShareList)
	a("POST /api/shares", s.handleShareCreate)
	a("DELETE /api/shares/{token}", s.handleShareDelete)

	// Public share links
	mux.HandleFunc("GET /s/{token}", s.handleSharePage)
	mux.HandleFunc("GET /s/{token}/info", s.handleShareInfo)
	mux.HandleFunc("GET /s/{token}/preview", s.handleSharePreview)
	mux.HandleFunc("POST /s/{token}/unlock", s.handleShareUnlock)
	mux.HandleFunc("GET /s/{token}/list", s.handleShareList2)
	mux.HandleFunc("GET /s/{token}/file", s.handleShareFile)
	mux.HandleFunc("GET /s/{token}/thumb", s.handleShareThumb)
	mux.HandleFunc("GET /s/{token}/zip", s.handleShareZip)

	if *s.cfg.WebDAV {
		dav := s.davHandler()
		mux.Handle("/dav/", dav)
		mux.Handle("/dav", dav)
	}

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		// Distinguish "wrong method" from "no such endpoint".
		var allowed []string
		for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
			r2 := r.Clone(r.Context())
			r2.Method = m
			if _, p := mux.Handler(r2); p != "/api/" && p != "" {
				allowed = append(allowed, m)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	var h http.Handler = mux
	h = s.commonHeaders(h)
	if s.cfg.LogRequests {
		h = s.logRequests(h)
	}
	return h
}

func (s *Server) commonHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	n      int64
}

func (w *statusWriter) WriteHeader(c int) {
	if w.status == 0 {
		w.status = c
	}
	w.ResponseWriter.WriteHeader(c)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(b)
	w.n += int64(n)
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"bytes", sw.n, "ms", time.Since(start).Milliseconds(), "ip", s.clientIP(r))
	})
}

// clientIP returns the client address, believing X-Forwarded-For only from
// configured trusted proxies.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !s.cfg.IsTrustedProxy(addr) {
		return host
	}
	xff := r.Header.Values("X-Forwarded-For")
	parts := strings.Split(strings.Join(xff, ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		p := strings.TrimSpace(parts[i])
		a, err := netip.ParseAddr(p)
		if err != nil {
			break
		}
		if !s.cfg.IsTrustedProxy(a) {
			return a.String()
		}
	}
	if xr := r.Header.Get("X-Real-IP"); xr != "" {
		if a, err := netip.ParseAddr(xr); err == nil {
			return a.String()
		}
	}
	return host
}

// ---- JSON helpers ----

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b errorBody
	b.Error.Code, b.Error.Message = code, msg
	writeJSON(w, status, b)
}

// apiError carries an explicit status and code.
type apiError struct {
	status int
	code   string
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(msg string) error { return &apiError{http.StatusBadRequest, "bad_request", msg} }

// fail maps an error to a JSON error response.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &ae):
		writeError(w, ae.status, ae.code, ae.msg)
	case errors.As(err, &mbe):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body too large")
	case errors.Is(err, files.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
	case errors.Is(err, files.ErrEscape):
		writeError(w, http.StatusForbidden, "forbidden_path", err.Error())
	case errors.Is(err, files.ErrNotDir):
		writeError(w, http.StatusBadRequest, "not_a_directory", err.Error())
	case errors.Is(err, files.ErrIsDir):
		writeError(w, http.StatusBadRequest, "is_a_directory", err.Error())
	case errors.Is(err, files.ErrOffsetMismatch):
		writeError(w, http.StatusConflict, "offset_mismatch", err.Error())
	case errors.Is(err, files.ErrUploadBusy):
		writeError(w, http.StatusConflict, "upload_busy", err.Error())
	case errors.Is(err, files.ErrUploadDone):
		writeError(w, http.StatusConflict, "upload_done", err.Error())
	case errors.Is(err, files.ErrParentMissing):
		writeError(w, http.StatusConflict, "parent_missing", err.Error())
	case errors.Is(err, files.ErrIncomplete):
		writeError(w, http.StatusBadRequest, "incomplete_chunk", err.Error())
	case errors.Is(err, files.ErrChecksum):
		writeError(w, http.StatusBadRequest, "checksum_mismatch", err.Error())
	case errors.Is(err, files.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "chunk_too_large", err.Error())
	case errors.Is(err, files.ErrTrashCrossDevice):
		s.log.Error("misconfiguration", "err", err)
		writeError(w, http.StatusInternalServerError, "trash_cross_device", err.Error())
	case errors.Is(err, files.ErrNoSpace):
		writeError(w, http.StatusInsufficientStorage, "insufficient_storage", err.Error())
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, fs.ErrExist), errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, "exists", "destination already exists")
	case errors.Is(err, fs.ErrPermission):
		writeError(w, http.StatusForbidden, "permission_denied", "permission denied on the server's filesystem")
	case errors.Is(err, store.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
	case errors.Is(err, context.Canceled):
		// client went away
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

// decodeJSON reads a JSON request body. It insists on Content-Type
// application/json: a cross-site HTML form can't send that type, so a form on
// another site can't post to the API (for example to sign a browser into an
// account the attacker controls).
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		return &apiError{http.StatusUnsupportedMediaType, "unsupported_media_type", "the request body must be JSON (Content-Type: application/json)"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		return badRequest(fmt.Sprintf("invalid JSON body: %v", err))
	}
	return nil
}

// ---- rate limiter ----

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	m      map[string]*bucket
}

type bucket struct {
	n     int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, m: map[string]*bucket{}}
}

// blocked reports whether any key is over the limit and for how long.
func (l *limiter) blocked(keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for _, k := range keys {
		if b, ok := l.m[k]; ok && now.Before(b.reset) && b.n >= l.max {
			return true, b.reset.Sub(now)
		}
	}
	return false, 0
}

func (l *limiter) fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for _, k := range keys {
		b, ok := l.m[k]
		if !ok || !now.Before(b.reset) {
			b = &bucket{reset: now.Add(l.window)}
			l.m[k] = b
		}
		b.n++
	}
}

func (l *limiter) reset(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.m, k)
	}
}

func (l *limiter) gc() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for k, b := range l.m {
		if !now.Before(b.reset) {
			delete(l.m, k)
		}
	}
}

func tooMany(w http.ResponseWriter, d time.Duration) {
	w.Header().Set("Retry-After", fmt.Sprint(int(d.Seconds())+1))
	writeError(w, http.StatusTooManyRequests, "too_many_requests", "too many failed attempts, try again later")
}
