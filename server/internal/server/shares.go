package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/store"
)

const shareUnlockTTL = 24 * time.Hour

type shareOut struct {
	*store.Share
	Name        string `json:"name"`
	URL         string `json:"url"`
	HasPassword bool   `json:"has_password"`
	Expired     bool   `json:"expired"`
}

func (s *Server) shareJSON(sh *store.Share) shareOut {
	name := path.Base(sh.Path)
	if sh.Path == "/" {
		name = "files"
	}
	return shareOut{Share: sh, Name: name, URL: s.cfg.BaseURL + "/s/" + sh.Token,
		HasPassword: sh.HasPassword(), Expired: sh.Expired(s.now())}
}

func (s *Server) handleShareCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path      string     `json:"path"`
		Password  string     `json:"password"`
		ExpiresAt *time.Time `json:"expires_at"`
		ExpiresIn int64      `json:"expires_in"` // seconds
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	rel, err := files.Clean(body.Path)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, fi, err := s.fs.Stat(rel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	exp := body.ExpiresAt
	if body.ExpiresIn > 0 {
		t := s.now().Add(time.Duration(body.ExpiresIn) * time.Second).UTC().Truncate(time.Second)
		exp = &t
	}
	if exp != nil && !exp.After(s.now()) {
		s.fail(w, r, badRequest("expiry must be in the future"))
		return
	}
	sh, err := s.store.CreateShare(authFrom(r).User.ID, files.APIPath(rel), fi.IsDir(), body.Password, exp)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.shareJSON(sh))
}

func (s *Server) handleShareList(w http.ResponseWriter, r *http.Request) {
	shares, err := s.store.ListShares(authFrom(r).User.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	filter := r.URL.Query().Get("path")
	out := []shareOut{}
	for _, sh := range shares {
		if filter != "" && sh.Path != filter {
			continue
		}
		out = append(out, s.shareJSON(sh))
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": out})
}

func (s *Server) handleShareDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteShare(authFrom(r).User.ID, r.PathValue("token")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- public share access ----

var errShareGone = &apiError{http.StatusGone, "share_expired", "this share link has expired"}
var errShareLocked = &apiError{http.StatusUnauthorized, "share_locked", "this share link needs a password"}

func (s *Server) unlockMAC(token string, exp int64) string {
	m := hmac.New(sha256.New, s.shareKey)
	fmt.Fprintf(m, "%s|%d", token, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func shareCookieName(token string) string { return "lc_share_" + token[:min(len(token), 12)] }

func (s *Server) shareUnlocked(r *http.Request, sh *store.Share) bool {
	if !sh.HasPassword() {
		return true
	}
	c, err := r.Cookie(shareCookieName(sh.Token))
	if err != nil {
		return false
	}
	expStr, mac, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || s.now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(s.unlockMAC(sh.Token, exp)))
}

// loadShare finds a live share link. With needUnlock it also requires the
// password cookie for protected links.
func (s *Server) loadShare(r *http.Request, needUnlock bool) (*store.Share, error) {
	token := r.PathValue("token")
	if len(token) < 16 || len(token) > 64 {
		return nil, store.ErrNotFound
	}
	sh, err := s.store.GetShare(token)
	if err != nil {
		return nil, err
	}
	if sh.Expired(s.now()) {
		return sh, errShareGone
	}
	if needUnlock && !s.shareUnlocked(r, sh) {
		return sh, errShareLocked
	}
	return sh, nil
}

// shareTarget resolves the ?path= of a share request. For a folder share it
// opens the shared folder as its own os.Root, so nothing outside it can be
// reached. For a file share only the file itself ("/" or "") is allowed.
func (s *Server) shareTarget(r *http.Request, sh *store.Share) (*os.Root, string, func(), error) {
	sub, err := files.Clean(r.URL.Query().Get("path"))
	if err != nil {
		return nil, "", nil, err
	}
	shareRel, err := files.Clean(sh.Path)
	if err != nil {
		return nil, "", nil, err
	}
	if sh.IsDir {
		root, err := s.fs.Root.OpenRoot(shareRel)
		if err != nil {
			return nil, "", nil, notFoundIfMissing(files.MapErr(err))
		}
		return root, sub, func() { root.Close() }, nil
	}
	if sub != "." {
		return nil, "", nil, fs.ErrNotExist
	}
	root, err := s.fs.Root.OpenRoot(path.Dir(shareRel))
	if err != nil {
		return nil, "", nil, notFoundIfMissing(files.MapErr(err))
	}
	base := path.Base(shareRel)
	if fi, err := root.Stat(base); err != nil || fi.IsDir() {
		root.Close()
		return nil, "", nil, fs.ErrNotExist
	}
	return root, base, func() { root.Close() }, nil
}

func notFoundIfMissing(err error) error {
	if errors.Is(err, files.ErrEscape) {
		return fs.ErrNotExist
	}
	return err
}

func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) {
	status := http.StatusOK
	sh, err := s.loadShare(r, false)
	if err != nil {
		sh = nil // an expired link no longer says what it was
		status = http.StatusNotFound
		if errors.Is(err, errShareGone) {
			status = http.StatusGone
		}
	}
	s.servePage(w, "share.html", status, s.shareMeta(r, sh))
}

func (s *Server) handleShareInfo(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"has_password": sh.HasPassword(), "unlocked": s.shareUnlocked(r, sh),
		"expires_at": sh.ExpiresAt, "type": "file"}
	if sh.IsDir {
		out["type"] = "dir"
	}
	if out["unlocked"] == true {
		root, rel, done, err := s.shareTarget(r, sh)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer done()
		fi, err := root.Stat(rel)
		if err != nil {
			s.fail(w, r, files.MapErr(err))
			return
		}
		e := files.NewEntry(rel, fi)
		e.Name, e.Path = s.shareJSON(sh).Name, "/"
		out["entry"] = listEntry{e, e.Type == "file" && s.thumbs.Supported(e.Name)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleShareUnlock(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	key := "share:" + s.clientIP(r)
	if blocked, d := s.shareLimit.blocked(key); blocked {
		tooMany(w, d)
		return
	}
	if !store.CheckSharePassword(sh, body.Password) {
		s.shareLimit.fail(key)
		writeError(w, http.StatusUnauthorized, "invalid_password", "wrong password")
		return
	}
	exp := s.now().Add(shareUnlockTTL).Unix()
	if sh.ExpiresAt != nil && sh.ExpiresAt.Unix() < exp {
		exp = sh.ExpiresAt.Unix()
	}
	http.SetCookie(w, &http.Cookie{
		Name: shareCookieName(sh.Token), Value: fmt.Sprintf("%d.%s", exp, s.unlockMAC(sh.Token, exp)),
		Path: "/s/" + sh.Token, Expires: time.Unix(exp, 0), HttpOnly: true,
		Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleShareList2(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !sh.IsDir {
		s.fail(w, r, files.ErrNotDir)
		return
	}
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer done()
	entries, err := files.ListRoot(root, rel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": files.APIPath(rel), "entries": s.withThumbs(entries)})
}

func (s *Server) handleShareFile(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer done()
	rg := r.Header.Get("Range")
	if r.Method == http.MethodGet && (rg == "" || strings.HasPrefix(rg, "bytes=0-")) {
		s.store.CountShareDownload(sh.Token)
	}
	if err := serveFile(w, r, root, rel, r.URL.Query().Get("inline") == "1"); err != nil {
		s.fail(w, r, err)
	}
}

func (s *Server) handleShareThumb(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer done()
	s.serveThumb(w, r, root, rel)
}

func (s *Server) handleShareZip(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !sh.IsDir {
		s.fail(w, r, files.ErrNotDir)
		return
	}
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer done()
	name := ""
	if rel == "." {
		name = s.shareJSON(sh).Name
	}
	s.store.CountShareDownload(sh.Token)
	if err := s.serveZip(w, r, root, rel, name); err != nil {
		s.fail(w, r, err)
	}
}
