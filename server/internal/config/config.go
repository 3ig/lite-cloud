// Package config loads the lite-cloud configuration file (TOML).
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the whole server configuration. Every directory must be an
// absolute path. TrashDir and UploadDir should live on the same filesystem as
// DataRoot (but outside it), so deletes and finished uploads are atomic
// renames instead of copies.
type Config struct {
	// DataRoot is the folder that is served. It is the only source of truth.
	DataRoot string `toml:"data_root"`
	// Listen is the TCP address, e.g. ":80" or "127.0.0.1:8080".
	Listen string `toml:"listen"`
	// BaseURL is the public URL, e.g. "https://cloud.example.com". Used for
	// share links and to decide whether cookies are Secure.
	BaseURL string `toml:"base_url"`
	// StateDir holds the SQLite database (users, tokens, share links).
	StateDir string `toml:"state_dir"`
	// CacheDir holds generated thumbnails. Safe to delete at any time.
	CacheDir string `toml:"cache_dir"`
	// UploadDir holds partial chunked uploads.
	UploadDir string `toml:"upload_dir"`
	// TrashDir holds deleted items for TrashDays days.
	TrashDir string `toml:"trash_dir"`
	// TrashDays is how long deleted items are kept (default 30).
	TrashDays int `toml:"trash_days"`
	// FFmpeg is the ffmpeg binary used for video/audio/HEIC thumbnails.
	// Empty means "look it up in PATH"; "off" disables it.
	FFmpeg string `toml:"ffmpeg"`
	// TrustedProxies lists proxy addresses/CIDRs whose X-Forwarded-For is
	// believed (for login rate limiting and logs).
	TrustedProxies []string `toml:"trusted_proxies"`
	// LogRequests logs every HTTP request.
	LogRequests bool `toml:"log_requests"`
	// WebDAV enables /dav/ (default true).
	WebDAV *bool `toml:"webdav"`

	trusted []netip.Prefix
}

// Load reads and validates a config file.
func Load(path string) (*Config, error) {
	c := &Config{}
	md, err := toml.DecodeFile(path, c)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		return nil, fmt.Errorf("config %s: unknown keys: %v", path, und)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

// Validate fills defaults and checks the values.
func (c *Config) Validate() error {
	if c.Listen == "" {
		c.Listen = ":80"
	}
	if c.TrashDays <= 0 {
		c.TrashDays = 30
	}
	if c.WebDAV == nil {
		t := true
		c.WebDAV = &t
	}
	dirs := map[string]*string{
		"data_root": &c.DataRoot, "state_dir": &c.StateDir, "cache_dir": &c.CacheDir,
		"upload_dir": &c.UploadDir, "trash_dir": &c.TrashDir,
	}
	for name, p := range dirs {
		if *p == "" {
			return fmt.Errorf("%s is required", name)
		}
		if !filepath.IsAbs(*p) {
			return fmt.Errorf("%s must be an absolute path", name)
		}
		*p = filepath.Clean(*p)
	}
	for name, p := range dirs {
		if name == "data_root" {
			continue
		}
		if *p == c.DataRoot || strings.HasPrefix(*p, c.DataRoot+string(filepath.Separator)) {
			return fmt.Errorf("%s must be outside data_root", name)
		}
	}
	if c.BaseURL == "" {
		return errors.New("base_url is required")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base_url must be an absolute http(s) URL")
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	c.trusted = nil
	for _, s := range c.TrustedProxies {
		if !strings.Contains(s, "/") {
			a, err := netip.ParseAddr(s)
			if err != nil {
				return fmt.Errorf("trusted_proxies: %q: %w", s, err)
			}
			c.trusted = append(c.trusted, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return fmt.Errorf("trusted_proxies: %q: %w", s, err)
		}
		c.trusted = append(c.trusted, p.Masked())
	}
	return nil
}

// SecureCookies reports whether the public URL is HTTPS.
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.BaseURL, "https://") }

// IsTrustedProxy reports whether addr is a configured proxy.
func (c *Config) IsTrustedProxy(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, p := range c.trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// EnsureDirs creates the state, cache, upload and trash directories. The data
// root must already exist.
func (c *Config) EnsureDirs() error {
	st, err := os.Stat(c.DataRoot)
	if err != nil {
		return fmt.Errorf("data_root: %w", err)
	}
	if !st.IsDir() {
		return fmt.Errorf("data_root %s is not a directory", c.DataRoot)
	}
	for _, d := range []string{c.StateDir, c.CacheDir, c.UploadDir, c.TrashDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	return nil
}
