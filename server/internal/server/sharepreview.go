package server

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/store"
)

// Link previews: chat and social apps fetch a shared link and build a card
// from its Open Graph tags. The card shows what is behind the link (name, type,
// size, a picture), but only for links that anyone can open anyway: for a
// password-protected link it doesn't even give away the name.

type sharePreview struct {
	title, description string
	large              bool // a real picture, worth a big card
}

func (s *Server) sharePreview(r *http.Request, sh *store.Share) sharePreview {
	via := "Shared via " + s.branding().Name
	generic := sharePreview{title: "Shared with you", description: via}
	if sh == nil {
		return sharePreview{title: "Link not available", description: s.branding().Name}
	}
	if sh.HasPassword() {
		return sharePreview{title: "Password-protected link", description: via}
	}
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		return generic
	}
	defer done()
	p := sharePreview{title: s.shareJSON(sh).Name}
	if sh.IsDir {
		entries, err := files.ListRoot(root, rel)
		if err != nil {
			return generic
		}
		items := fmt.Sprintf("%d items", len(entries))
		if len(entries) == 1 {
			items = "1 item"
		}
		p.description = "Folder · " + items + " · " + via
		p.large = len(s.previewCandidates(entries)) > 0
		return p
	}
	fi, err := root.Stat(rel)
	if err != nil {
		return generic
	}
	e := files.NewEntry(rel, fi)
	p.description = fileKind(e) + " · " + fmtBytes(e.Size) + " · " + via
	p.large = isPicture(e) && s.thumbs.Supported(e.Name)
	return p
}

func isPicture(e files.Entry) bool {
	return strings.HasPrefix(e.Mime, "image/") || strings.HasPrefix(e.Mime, "video/")
}

// previewCandidates picks the files of a folder to try as its picture: a few
// images, then videos.
func (s *Server) previewCandidates(entries []files.Entry) []files.Entry {
	const most = 3
	var out []files.Entry
	for _, kind := range []string{"image/", "video/"} {
		for _, e := range entries {
			if len(out) == most {
				return out
			}
			if e.Type == "file" && strings.HasPrefix(e.Mime, kind) && s.thumbs.Supported(e.Name) {
				out = append(out, e)
			}
		}
	}
	return out
}

func fileKind(e files.Entry) string {
	switch {
	case strings.HasPrefix(e.Mime, "image/"):
		return "Photo"
	case strings.HasPrefix(e.Mime, "video/"):
		return "Video"
	case strings.HasPrefix(e.Mime, "audio/"):
		return "Audio"
	}
	if ext := strings.TrimPrefix(path.Ext(e.Name), "."); ext != "" && len(ext) <= 5 {
		return strings.ToUpper(ext) + " file"
	}
	return "File"
}

// fmtBytes formats a size like the web UI does (1024-based).
func fmtBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, units := float64(n)/1024, []string{"KB", "MB", "GB", "TB"}
	i := 0
	for v >= 1023.5 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if v < 10 {
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}

// shareMeta renders the tags that go into the share page's <head>. sh is nil
// for links that don't exist or have expired.
func (s *Server) shareMeta(r *http.Request, sh *store.Share) string {
	p := s.sharePreview(r, sh)
	img, card := s.cfg.BaseURL+"/static/icon-512.png", "summary"
	var b strings.Builder
	meta := func(attr, key, value string) {
		fmt.Fprintf(&b, "<meta %s=\"%s\" content=\"%s\">\n", attr, key, html.EscapeString(strings.ToValidUTF8(value, "\uFFFD")))
	}
	if sh != nil {
		img = s.cfg.BaseURL + "/s/" + sh.Token + "/preview"
		meta("property", "og:url", s.cfg.BaseURL+"/s/"+sh.Token)
	}
	if p.large {
		card = "summary_large_image"
	}
	meta("property", "og:type", "website")
	meta("property", "og:site_name", s.branding().Name)
	meta("property", "og:title", p.title)
	meta("property", "og:description", p.description)
	meta("property", "og:image", img)
	meta("name", "description", p.description)
	meta("name", "twitter:card", card)
	return b.String()
}

// handleSharePreview serves the picture of the link's card: a thumbnail of the
// shared file (or of a picture in the shared folder), otherwise the app icon.
func (s *Server) handleSharePreview(w http.ResponseWriter, r *http.Request) {
	sh, err := s.loadShare(r, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !sh.HasPassword() && s.serveSharePicture(w, r, sh) {
		return
	}
	b, err := webFS.ReadFile("web/static/icon-512.png")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "icon.png", time.Time{}, bytes.NewReader(b))
}

func (s *Server) serveSharePicture(w http.ResponseWriter, r *http.Request, sh *store.Share) bool {
	root, rel, done, err := s.shareTarget(r, sh)
	if err != nil {
		return false
	}
	defer done()
	rels := []string{rel}
	if sh.IsDir {
		entries, err := files.ListRoot(root, rel)
		if err != nil {
			return false
		}
		rels = nil
		for _, e := range s.previewCandidates(entries) {
			rels = append(rels, path.Join(rel, e.Name))
		}
	}
	for _, p := range rels {
		f, err := s.previewThumb(r, root, p)
		if err != nil {
			continue
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return false
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, "preview.jpg", st.ModTime(), f)
		return true
	}
	return false
}

func (s *Server) previewThumb(r *http.Request, root *os.Root, rel string) (*os.File, error) {
	fi, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, errors.New("is a folder")
	}
	return s.thumbs.Get(r.Context(), root, rel, fi, 1024)
}
