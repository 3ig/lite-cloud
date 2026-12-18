package server

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web
var webFS embed.FS

const pageCSP = "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self'; " +
	"script-src 'self'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-src 'self'; object-src 'none'; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

// servePage sends an embedded page. head is extra HTML for its <head>; callers
// must have escaped it.
func (s *Server) servePage(w http.ResponseWriter, name string, status int, head string) {
	b, err := webFS.ReadFile("web/" + name)
	if err != nil {
		http.Error(w, "missing page", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pageCSP)
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	b = s.brandPage(b)
	if head != "" {
		b = bytes.Replace(b, []byte("</head>"), []byte(head+"</head>"), 1)
	}
	w.Write(b)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.servePage(w, "index.html", http.StatusOK, "")
}

func staticHandler() http.Handler {
	sub, _ := fs.Sub(webFS, "web/static")
	fsrv := http.StripPrefix("/static/", http.FileServerFS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fsrv.ServeHTTP(w, r)
	})
}
