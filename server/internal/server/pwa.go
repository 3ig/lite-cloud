package server

import (
	"encoding/json"
	"net/http"
	"unicode/utf8"
)

// accentHex is each accent preset's light-theme colour as #rrggbb, for places
// that want a plain hex colour (the web app manifest's theme_color).
var accentHex = map[string]string{
	"default": "#18181b",
	"blue":    "#155dfc",
	"violet":  "#7f22fe",
	"green":   "#008236",
	"orange":  "#f54900",
	"rose":    "#ec003f",
	"red":     "#e7000b",
	"yellow":  "#f0b100",
	"teal":    "#009689",
}

func themeColor(accent string) string {
	if hexColor.MatchString(accent) {
		return accent
	}
	if c, ok := accentHex[accent]; ok {
		return c
	}
	return accentHex[defaultAccent]
}

// shortName keeps the name under the home screen's limit of about 12 characters.
func shortName(name string) string {
	if utf8.RuneCountInString(name) <= 12 {
		return name
	}
	return string([]rune(name)[:12])
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

// GET /manifest.webmanifest: the web app manifest, so phones and desktop
// browsers can install the web UI. Name and colour follow the instance branding.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	b := s.branding()
	m := map[string]any{
		"id":               "/",
		"name":             b.Name,
		"short_name":       shortName(b.Name),
		"description":      "Your files, on your own server.",
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"theme_color":      themeColor(b.Accent),
		"background_color": "#ffffff",
		"icons": []manifestIcon{
			{Src: "/static/icon-192.png", Sizes: "192x192", Type: "image/png", Purpose: "any"},
			{Src: "/static/icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "any"},
			{Src: "/static/icon-maskable-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
			{Src: "/static/icon.svg", Sizes: "any", Type: "image/svg+xml", Purpose: "any"},
		},
		// Android's share sheet posts shared files here; the service worker
		// (sw.js) catches the POST, keeps the files and opens the app.
		"share_target": map[string]any{
			"action":  "/share-target",
			"method":  "POST",
			"enctype": "multipart/form-data",
			"params": map[string]any{
				"files": []map[string]any{{"name": "files", "accept": []string{"*/*"}}},
			},
		},
	}
	h := w.Header()
	h.Set("Content-Type", "application/manifest+json")
	h.Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

// GET /sw.js: the service worker. It lives at the root so its scope is the
// whole app; the file itself is built from ui/src/sw.ts like the other bundles.
func (s *Server) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/static/sw.js")
	if err != nil {
		http.Error(w, "missing service worker", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Service-Worker-Allowed", "/")
	w.Write(b)
}

// POST /share-target: normally the service worker answers this itself. If it
// reaches the server (no service worker yet), the shared files can't be kept,
// so send the browser to the app with a note to say so.
func (s *Server) handleShareTarget(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/?share-target=failed", http.StatusSeeOther)
}
