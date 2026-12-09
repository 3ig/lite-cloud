package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Branding is the instance's name and primary colour, shared by every user and
// shown on the login page and on public share pages too.
type Branding struct {
	// Name replaces "lite-cloud" in the logo, the login page and page titles.
	Name string `json:"name"`
	// Accent is a preset id (see accentPresets) or a "#rrggbb" colour.
	Accent string `json:"accent"`
}

const (
	defaultName   = "lite-cloud"
	defaultAccent = "default"
	maxNameRunes  = 40
)

// accentPresets are colour pairs (light theme, dark theme) for --primary and
// its text colour, in the oklch colours of the shadcn/ui themes.
var accentPresets = map[string]struct{ light, lightFg, dark, darkFg string }{
	"blue":   {"oklch(0.546 0.245 262.881)", "oklch(0.985 0 0)", "oklch(0.623 0.214 259.815)", "oklch(0.985 0 0)"},
	"violet": {"oklch(0.541 0.281 293.009)", "oklch(0.985 0 0)", "oklch(0.606 0.25 292.717)", "oklch(0.985 0 0)"},
	"green":  {"oklch(0.527 0.154 150.069)", "oklch(0.982 0.018 155.826)", "oklch(0.696 0.17 162.48)", "oklch(0.266 0.065 152.934)"},
	"orange": {"oklch(0.646 0.222 41.116)", "oklch(0.985 0 0)", "oklch(0.705 0.213 47.604)", "oklch(0.21 0.006 285.885)"},
	"rose":   {"oklch(0.586 0.253 17.585)", "oklch(0.985 0 0)", "oklch(0.645 0.246 16.439)", "oklch(0.985 0 0)"},
	"red":    {"oklch(0.577 0.245 27.325)", "oklch(0.985 0 0)", "oklch(0.637 0.237 25.331)", "oklch(0.985 0 0)"},
	"yellow": {"oklch(0.795 0.184 86.047)", "oklch(0.421 0.095 57.708)", "oklch(0.795 0.184 86.047)", "oklch(0.421 0.095 57.708)"},
	"teal":   {"oklch(0.6 0.118 184.704)", "oklch(0.985 0 0)", "oklch(0.704 0.14 182.503)", "oklch(0.21 0.006 285.885)"},
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// brandState caches the branding and its generated stylesheet.
type brandState struct {
	mu   sync.RWMutex
	b    Branding
	css  []byte
	etag string
}

func (s *Server) loadBranding() error {
	b := Branding{Name: defaultName, Accent: defaultAccent}
	if v, ok, err := s.store.Setting("name"); err != nil {
		return err
	} else if ok {
		b.Name = v
	}
	if v, ok, err := s.store.Setting("accent"); err != nil {
		return err
	} else if ok {
		b.Accent = v
	}
	s.setBranding(b)
	return nil
}

func (s *Server) setBranding(b Branding) {
	css := brandCSS(b.Accent)
	sum := sha256.Sum256(css)
	s.brand.mu.Lock()
	s.brand.b, s.brand.css, s.brand.etag = b, css, `"`+hex.EncodeToString(sum[:8])+`"`
	s.brand.mu.Unlock()
}

func (s *Server) branding() Branding {
	s.brand.mu.RLock()
	defer s.brand.mu.RUnlock()
	return s.brand.b
}

// cleanName trims a name and checks its length and characters.
func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return defaultName, nil
	}
	if utf8.RuneCountInString(name) > maxNameRunes {
		return "", badRequest(fmt.Sprintf("the name can be at most %d characters", maxNameRunes))
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", badRequest("the name contains a control character")
		}
	}
	return name, nil
}

func cleanAccent(a string) (string, error) {
	a = strings.TrimSpace(a)
	if a == "" || a == defaultAccent {
		return defaultAccent, nil
	}
	if _, ok := accentPresets[a]; ok {
		return a, nil
	}
	if hexColor.MatchString(a) {
		return strings.ToLower(a), nil
	}
	return "", badRequest(`accent must be "default", a preset name or a #rrggbb colour`)
}

// PUT /api/settings/branding {"name": "...", "accent": "..."}. Either field may
// be left out to keep it; an empty string resets it to the default.
func (s *Server) handleSetBranding(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   *string `json:"name"`
		Accent *string `json:"accent"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	b := s.branding()
	if body.Name != nil {
		n, err := cleanName(*body.Name)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		b.Name = n
	}
	if body.Accent != nil {
		a, err := cleanAccent(*body.Accent)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		b.Accent = a
	}
	store := func(k, v, def string) error {
		if v == def {
			v = ""
		}
		return s.store.SetSetting(k, v)
	}
	if err := store("name", b.Name, defaultName); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := store("accent", b.Accent, defaultAccent); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setBranding(b)
	s.log.Info("branding changed", "user", authFrom(r).User.Username, "name", b.Name, "accent", b.Accent)
	writeJSON(w, http.StatusOK, b)
}

// GET /brand.css: the colour variables for the chosen accent, loaded by every
// page right after app.css, so the colour is there on the first paint.
func (s *Server) handleBrandCSS(w http.ResponseWriter, r *http.Request) {
	s.brand.mu.RLock()
	css, etag := s.brand.css, s.brand.etag
	s.brand.mu.RUnlock()
	h := w.Header()
	h.Set("Content-Type", "text/css; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(css)
}

func brandCSS(accent string) []byte {
	var light, lightFg, dark, darkFg string
	if p, ok := accentPresets[accent]; ok {
		light, lightFg, dark, darkFg = p.light, p.lightFg, p.dark, p.darkFg
	} else if hexColor.MatchString(accent) {
		fg := "oklch(0.985 0 0)"
		if luminance(accent) > 0.45 {
			fg = "oklch(0.21 0.006 285.885)"
		}
		light, lightFg, dark, darkFg = accent, fg, accent, fg
	} else {
		return []byte("/* default colours */\n")
	}
	vars := func(p, fg string) string {
		return fmt.Sprintf("--primary: %s; --primary-foreground: %s; --ring: %s; --progress: %s;", p, fg, p, p)
	}
	return []byte(fmt.Sprintf(":root { %s }\n:root[data-theme=\"dark\"] { %s }\n", vars(light, lightFg), vars(dark, darkFg)))
}

// luminance is the WCAG relative luminance of a #rrggbb colour.
func luminance(hexc string) float64 {
	ch := func(i int) float64 {
		v, _ := strconv.ParseUint(hexc[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5)
}

// brandPage swaps the product name in a page's <title> for the instance name.
func (s *Server) brandPage(page []byte) []byte {
	name := s.branding().Name
	if name == defaultName {
		return page
	}
	return []byte(strings.Replace(string(page), "lite-cloud</title>", html.EscapeString(name)+"</title>", 1))
}
