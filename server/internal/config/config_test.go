package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestLoadFromEnvOnly(t *testing.T) {
	c, err := load(filepath.Join(t.TempDir(), "missing.toml"), envMap(map[string]string{
		"LITE_CLOUD_DATA_ROOT":       "/data/files",
		"LITE_CLOUD_BASE_URL":        "https://cloud.example.com/",
		"LITE_CLOUD_STATE_DIR":       "/data/.lite-cloud/state",
		"LITE_CLOUD_CACHE_DIR":       "/data/.lite-cloud/cache",
		"LITE_CLOUD_UPLOAD_DIR":      "/data/.lite-cloud/uploads",
		"LITE_CLOUD_TRASH_DIR":       "/data/.lite-cloud/trash",
		"LITE_CLOUD_LISTEN":          ":8080",
		"LITE_CLOUD_TRASH_DAYS":      "14",
		"LITE_CLOUD_TRUSTED_PROXIES": "172.16.0.0/12, 10.0.0.1",
		"LITE_CLOUD_WEBDAV":          "false",
		"LITE_CLOUD_LOG_REQUESTS":    "1",
		"LITE_CLOUD_UPDATE_CHECK":    "false",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.DataRoot != "/data/files" || c.Listen != ":8080" || c.TrashDays != 14 || *c.WebDAV || !c.LogRequests || *c.UpdateCheck {
		t.Errorf("unexpected config: %+v", c)
	}
	if c.BaseURL != "https://cloud.example.com" {
		t.Errorf("base_url = %q", c.BaseURL)
	}
	if len(c.TrustedProxies) != 2 || len(c.trusted) != 2 {
		t.Errorf("trusted proxies = %v", c.TrustedProxies)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte(`
data_root = "/srv/files"
base_url = "http://localhost"
state_dir = "/srv/state"
cache_dir = "/srv/cache"
upload_dir = "/srv/uploads"
trash_dir = "/srv/trash"
listen = ":80"
`), 0o600)
	c, err := load(path, envMap(map[string]string{"LITE_CLOUD_LISTEN": "127.0.0.1:9000"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.DataRoot != "/srv/files" {
		t.Errorf("unexpected config: %+v", c)
	}
}

func TestMissingFileWithoutEnv(t *testing.T) {
	_, err := load(filepath.Join(t.TempDir(), "missing.toml"), envMap(nil))
	if err == nil {
		t.Fatal("expected an error for a missing file and no environment")
	}
}

func TestBadEnvValues(t *testing.T) {
	for k, v := range map[string]string{"LITE_CLOUD_TRASH_DAYS": "soon", "LITE_CLOUD_WEBDAV": "maybe"} {
		_, err := load(filepath.Join(t.TempDir(), "missing.toml"), envMap(map[string]string{k: v}))
		if err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: err = %v", k, v, err)
		}
	}
}
