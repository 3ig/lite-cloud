// Package config loads the lite-cloud configuration file (TOML).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	// Listen is the TCP address (default ":8080"), e.g. ":80" or "127.0.0.1:8080".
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
	// UpdateCheck asks GitHub once a day whether a newer release exists, so
	// Settings can say so (default true). It never installs anything.
	UpdateCheck *bool `toml:"update_check"`

	trusted []netip.Prefix
}

// EnvPrefix starts the environment variables that set config keys: data_root
// is LITE_CLOUD_DATA_ROOT, base_url is LITE_CLOUD_BASE_URL, and so on.
const EnvPrefix = "LITE_CLOUD_"

// Load reads a config file, applies LITE_CLOUD_* environment variables on top,
// and validates the result. A missing file is fine when the environment sets
// the config instead (the usual case in a container).
func Load(path string) (*Config, error) {
	return load(path, os.LookupEnv)
}

func load(path string, env func(string) (string, bool)) (*Config, error) {
	c := &Config{}
	md, err := toml.DecodeFile(path, c)
	switch {
	case err == nil:
		if und := md.Undecoded(); len(und) > 0 {
			return nil, fmt.Errorf("config %s: unknown keys: %v", path, und)
		}
	case errors.Is(err, fs.ErrNotExist) && hasEnvConfig(env):
		path = "from environment"
	default:
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if err := c.applyEnv(env); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

// envKeys lists the keys that can come from the environment.
var envKeys = []string{
	"data_root", "listen", "base_url", "state_dir", "cache_dir", "upload_dir", "trash_dir",
	"trash_days", "ffmpeg", "trusted_proxies", "log_requests", "webdav", "update_check",
}

func envName(key string) string { return EnvPrefix + strings.ToUpper(key) }

func hasEnvConfig(env func(string) (string, bool)) bool {
	for _, k := range envKeys {
		if _, ok := env(envName(k)); ok {
			return true
		}
	}
	return false
}

// applyEnv overrides keys with LITE_CLOUD_* variables that are set.
// trusted_proxies is a comma-separated list; booleans accept true/false/1/0.
func (c *Config) applyEnv(env func(string) (string, bool)) error {
	for _, k := range envKeys {
		v, ok := env(envName(k))
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "data_root":
			c.DataRoot = v
		case "listen":
			c.Listen = v
		case "base_url":
			c.BaseURL = v
		case "state_dir":
			c.StateDir = v
		case "cache_dir":
			c.CacheDir = v
		case "upload_dir":
			c.UploadDir = v
		case "trash_dir":
			c.TrashDir = v
		case "ffmpeg":
			c.FFmpeg = v
		case "trash_days":
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("%s: %q is not a number", envName(k), v)
			}
			c.TrashDays = n
		case "trusted_proxies":
			c.TrustedProxies = nil
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					c.TrustedProxies = append(c.TrustedProxies, p)
				}
			}
		case "log_requests", "webdav", "update_check":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return fmt.Errorf("%s: %q is not true or false", envName(k), v)
			}
			switch k {
			case "log_requests":
				c.LogRequests = b
			case "webdav":
				c.WebDAV = &b
			default:
				c.UpdateCheck = &b
			}
		}
	}
	return nil
}

// Validate fills defaults and checks the values.
func (c *Config) Validate() error {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.TrashDays <= 0 {
		c.TrashDays = 30
	}
	if c.WebDAV == nil {
		t := true
		c.WebDAV = &t
	}
	if c.UpdateCheck == nil {
		t := true
		c.UpdateCheck = &t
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
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("data_root %s does not exist: create it first (it is never created automatically, so a typo can't start serving an empty folder)", c.DataRoot)
	}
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
