package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/store"
)

const (
	sessionCookie = "lc_session"
	csrfHeader    = "X-LC-CSRF"
)

type authInfo struct {
	User    *store.User
	TokenID int64
	Kind    string // "session", "app" or "basic"
	secret  string
}

type ctxKey struct{}

func authFrom(r *http.Request) *authInfo {
	a, _ := r.Context().Value(ctxKey{}).(*authInfo)
	return a
}

// ---- token cache ----

type cachedToken struct {
	tok     *store.Token
	user    *store.User
	expires time.Time
}

type tokenCache struct {
	mu      sync.Mutex
	m       map[string]cachedToken
	touched map[int64]time.Time
}

func newTokenCache() *tokenCache {
	return &tokenCache{m: map[string]cachedToken{}, touched: map[int64]time.Time{}}
}

func (c *tokenCache) clear() {
	c.mu.Lock()
	c.m = map[string]cachedToken{}
	c.mu.Unlock()
}

// lookupToken resolves a token secret, caching results for a minute.
func (s *Server) lookupToken(secret, kind string) (*store.Token, *store.User, error) {
	key := kind + ":" + secret
	c := s.tokens
	c.mu.Lock()
	ct, ok := c.m[key]
	c.mu.Unlock()
	now := time.Now()
	if ok && now.Before(ct.expires) && (ct.tok.ExpiresAt == nil || now.Before(*ct.tok.ExpiresAt)) {
		return ct.tok, ct.user, nil
	}
	tok, user, err := s.store.LookupToken(secret, kind)
	if err != nil {
		return nil, nil, err
	}
	c.mu.Lock()
	if len(c.m) > 10000 {
		c.m = map[string]cachedToken{}
	}
	c.m[key] = cachedToken{tok, user, now.Add(time.Minute)}
	last := c.touched[tok.ID]
	touch := now.Sub(last) > 5*time.Minute
	if touch {
		c.touched[tok.ID] = now
	}
	c.mu.Unlock()
	if touch {
		s.store.TouchToken(tok.ID)
	}
	return tok, user, nil
}

// authenticate checks Bearer tokens and the session cookie.
func (s *Server) authenticate(r *http.Request) (*authInfo, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, cred, _ := strings.Cut(h, " ")
		if !strings.EqualFold(scheme, "Bearer") || cred == "" {
			return nil, store.ErrNotFound
		}
		tok, user, err := s.lookupToken(strings.TrimSpace(cred), store.KindApp)
		if err != nil {
			return nil, err
		}
		return &authInfo{User: user, TokenID: tok.ID, Kind: store.KindApp, secret: cred}, nil
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		tok, user, err := s.lookupToken(c.Value, store.KindSession)
		if err != nil {
			return nil, err
		}
		return &authInfo{User: user, TokenID: tok.ID, Kind: store.KindSession, secret: c.Value}, nil
	}
	return nil, store.ErrNotFound
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func (s *Server) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, err := s.authenticate(r)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.fail(w, r, err)
				return
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		// Cookie-authenticated state changes need a custom header, which a
		// cross-site form or image cannot send (CSRF protection).
		if a.Kind == store.KindSession && !safeMethod(r.Method) && r.Header.Get(csrfHeader) == "" {
			writeError(w, http.StatusForbidden, "csrf", "missing "+csrfHeader+" header")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
	})
}

// ---- handlers ----

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Name     string `json:"name,omitempty"` // token name, for /api/auth/token
}

// checkLogin verifies credentials with rate limiting by IP and username.
func (s *Server) checkLogin(w http.ResponseWriter, r *http.Request, c credentials) (*store.User, bool) {
	ipKey := "ip:" + s.clientIP(r)
	userKey := "user:" + strings.ToLower(c.Username)
	if blocked, d := s.loginLimit.blocked(ipKey); blocked {
		tooMany(w, d)
		return nil, false
	}
	if blocked, d := s.userLimit.blocked(userKey); blocked {
		tooMany(w, d)
		return nil, false
	}
	u, err := s.store.CheckPassword(c.Username, c.Password)
	if err != nil {
		if errors.Is(err, store.ErrBadPassword) {
			s.loginLimit.fail(ipKey)
			s.userLimit.fail(userKey)
			s.log.Warn("login failed", "user", c.Username, "ip", s.clientIP(r))
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
			return nil, false
		}
		s.fail(w, r, err)
		return nil, false
	}
	s.userLimit.reset(userKey)
	return u, true
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := decodeJSON(w, r, &c); err != nil {
		s.fail(w, r, err)
		return
	}
	u, ok := s.checkLogin(w, r, c)
	if !ok {
		return
	}
	secret, _, err := s.store.CreateToken(u.ID, store.KindSession, truncate(r.UserAgent(), 120), store.SessionTTL)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: secret, Path: "/", MaxAge: int(store.SessionTTL.Seconds()),
		HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleTokenLogin(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := decodeJSON(w, r, &c); err != nil {
		s.fail(w, r, err)
		return
	}
	u, ok := s.checkLogin(w, r, c)
	if !ok {
		return
	}
	s.issueAppToken(w, r, u, c.Name)
}

func (s *Server) issueAppToken(w http.ResponseWriter, r *http.Request, u *store.User, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "app"
	}
	secret, tok, err := s.store.CreateToken(u.ID, store.KindApp, truncate(name, 100), 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": secret, "info": tok, "user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	a := authFrom(r)
	if err := s.store.DeleteTokenSecret(a.secret); err != nil {
		s.fail(w, r, err)
		return
	}
	s.tokens.clear()
	if a.Kind == store.KindSession {
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
			HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) serverInfo() map[string]any {
	b := s.branding()
	return map[string]any{
		"name": b.Name, "accent": b.Accent, "version": Version, "webdav": *s.cfg.WebDAV,
		"video_thumbnails": s.thumbs.FFmpeg() != "",
		"chunk_size":       files.ChunkSize, "max_chunk_size": files.MaxChunkSize,
		"trash_days": s.cfg.TrashDays, "base_url": s.cfg.BaseURL,
	}
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.serverInfo())
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	a := authFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{"user": a.User, "auth": a.Kind, "server": s.serverInfo()})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	a := authFrom(r)
	if _, ok := s.checkLogin(w, r, credentials{Username: a.User.Username, Password: body.Current}); !ok {
		return
	}
	if err := s.store.SetPassword(a.User.Username, body.New); err != nil {
		s.fail(w, r, err)
		return
	}
	s.tokens.clear()
	s.davAuth.clear()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	toks, err := s.store.ListTokens(authFrom(r).User.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cur := authFrom(r)
	type out struct {
		store.Token
		Current bool `json:"current"`
	}
	res := make([]out, 0, len(toks))
	for _, t := range toks {
		res = append(res, out{t, cur.Kind == store.KindApp && cur.TokenID == t.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": res})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	s.issueAppToken(w, r, authFrom(r).User, body.Name)
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if err := s.store.DeleteToken(authFrom(r).User.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.tokens.clear()
	s.davAuth.clear()
	w.WriteHeader(http.StatusNoContent)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ---- WebDAV basic auth cache ----

type davAuthCache struct {
	mu sync.Mutex
	m  map[[32]byte]davAuthEntry
}

type davAuthEntry struct {
	user    *store.User
	expires time.Time
}

func newDavAuthCache() *davAuthCache { return &davAuthCache{m: map[[32]byte]davAuthEntry{}} }

func (c *davAuthCache) clear() {
	c.mu.Lock()
	c.m = map[[32]byte]davAuthEntry{}
	c.mu.Unlock()
}

// basicAuth accepts username+password or username+app token. Successful
// checks are cached for five minutes because bcrypt is slow and WebDAV
// clients send many requests.
func (s *Server) basicAuth(w http.ResponseWriter, r *http.Request) (*authInfo, bool) {
	user, pass, ok := r.BasicAuth()
	if !ok {
		if a, err := s.authenticate(r); err == nil && a.Kind == store.KindApp {
			return a, true
		}
		return nil, false
	}
	key := sha256.Sum256([]byte(user + "\x00" + pass))
	s.davAuth.mu.Lock()
	e, hit := s.davAuth.m[key]
	s.davAuth.mu.Unlock()
	if hit && time.Now().Before(e.expires) {
		return &authInfo{User: e.user, Kind: "basic"}, true
	}
	ipKey := "ip:" + s.clientIP(r)
	if blocked, _ := s.loginLimit.blocked(ipKey); blocked {
		return nil, false
	}
	var u *store.User
	if strings.HasPrefix(pass, "lc_") {
		if _, tu, err := s.store.LookupToken(pass, store.KindApp); err == nil && strings.EqualFold(tu.Username, user) {
			u = tu
		}
	}
	if u == nil {
		var err error
		if u, err = s.store.CheckPassword(user, pass); err != nil {
			s.loginLimit.fail(ipKey)
			return nil, false
		}
	}
	s.davAuth.mu.Lock()
	if len(s.davAuth.m) > 1000 {
		s.davAuth.m = map[[32]byte]davAuthEntry{}
	}
	s.davAuth.m[key] = davAuthEntry{u, time.Now().Add(5 * time.Minute)}
	s.davAuth.mu.Unlock()
	return &authInfo{User: u, Kind: "basic"}, true
}
