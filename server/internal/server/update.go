package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The update check asks GitHub, once a day, for the newest lite-cloud server
// release, so Settings can say when a newer version exists. It only reads:
// installing an update is left to the admin (the service user can't replace
// its own binary, which is deliberate). Turn it off with update_check = false.

// releasesURL can be changed at build time, for a fork:
// -ldflags "-X github.com/3ig/lite-cloud/server/internal/server.releasesURL=..."
var releasesURL = "https://api.github.com/repos/3ig/lite-cloud/releases?per_page=30"

const (
	releasePrefix = "server-" // server tags are server-v1.2.3
	updateEvery   = 24 * time.Hour
	updateFirst   = time.Minute // first check, shortly after start
)

type updateInfo struct {
	Latest  string    // newest stable release, e.g. "v0.2.0" ("" until known)
	URL     string    // its release page
	Checked time.Time // last successful check
}

type updateState struct {
	mu   sync.Mutex
	info updateInfo
	// url and client are replaceable in tests.
	url    string
	client *http.Client
}

func (s *Server) updateCheckEnabled() bool {
	return *s.cfg.UpdateCheck && Version != "dev" && parseVersion(Version) != nil
}

// UpdateChecker checks for a newer release now and then until ctx ends. It
// does nothing when the check is turned off or this is a development build.
func (s *Server) UpdateChecker(ctx context.Context) {
	if !s.updateCheckEnabled() {
		return
	}
	t := time.NewTimer(updateFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.checkForUpdate(ctx); err != nil {
			s.log.Debug("update check failed", "err", err)
			t.Reset(time.Hour) // try again sooner after a failure
			continue
		}
		t.Reset(updateEvery)
	}
}

func (s *Server) checkForUpdate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", s.update.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lite-cloud/"+Version)
	resp, err := s.update.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var releases []struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil {
		return err
	}
	var best updateInfo
	var bestV []int
	for _, r := range releases {
		v, ok := strings.CutPrefix(r.Tag, releasePrefix)
		if !ok || r.Draft || r.Prerelease || strings.Contains(v, "-") {
			continue
		}
		pv := parseVersion(v)
		if pv == nil {
			continue
		}
		if bestV == nil || compareVersions(pv, bestV) > 0 {
			best, bestV = updateInfo{Latest: v, URL: r.URL}, pv
		}
	}
	if !strings.HasPrefix(best.URL, "https://github.com/") {
		best.URL = ""
	}
	best.Checked = s.now().UTC()
	s.update.mu.Lock()
	s.update.info = best
	s.update.mu.Unlock()
	return nil
}

// parseVersion reads "v1.2.3" (with an optional "-suffix", which is dropped)
// as [1 2 3 pre], where pre is 0 for a pre-release and 1 otherwise. nil if it
// isn't a version.
func parseVersion(v string) []int {
	v, ok := strings.CutPrefix(v, "v")
	if !ok {
		return nil
	}
	pre := 1
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, pre = v[:i], 0
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 0, 4)
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out = append(out, n)
	}
	return append(out, pre)
}

func compareVersions(a, b []int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	s.update.mu.Lock()
	info := s.update.info
	s.update.mu.Unlock()
	out := map[string]any{
		"enabled": s.updateCheckEnabled(), "current": Version,
		"latest": nil, "available": false, "url": nil, "checked_at": nil,
	}
	if info.Latest != "" {
		out["latest"] = info.Latest
		if info.URL != "" {
			out["url"] = info.URL
		}
		if cur := parseVersion(Version); cur != nil {
			out["available"] = compareVersions(parseVersion(info.Latest), cur) > 0
		}
	}
	if !info.Checked.IsZero() {
		out["checked_at"] = info.Checked
	}
	writeJSON(w, http.StatusOK, out)
}
