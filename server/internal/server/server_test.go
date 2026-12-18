package server

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/3ig/lite-cloud/server/internal/config"
	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/store"
)

type testEnv struct {
	t       *testing.T
	srv     *Server
	ts      *httptest.Server
	data    string
	outside string
	token   string // app token for "alice"
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	store.BcryptCost = 4
	base := t.TempDir()
	cfg := &config.Config{
		DataRoot: filepath.Join(base, "data"), StateDir: filepath.Join(base, "state"),
		CacheDir: filepath.Join(base, "cache"), UploadDir: filepath.Join(base, "uploads"),
		TrashDir: filepath.Join(base, "trash"), BaseURL: "http://cloud.test", FFmpeg: "off",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(cfg.DataRoot, 0o755)
	os.MkdirAll(filepath.Join(base, "outside"), 0o755)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fsys, err := files.New(cfg.DataRoot, cfg.TrashDir, cfg.UploadDir, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fsys.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := New(cfg, st, fsys, log)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser("alice", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := st.CreateToken(u.ID, store.KindApp, "test", 0)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testEnv{t: t, srv: srv, ts: ts, data: cfg.DataRoot, outside: filepath.Join(base, "outside"), token: tok}
}

func (e *testEnv) write(rel, content string) {
	p := filepath.Join(e.data, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// do sends a request with the app token (unless auth is false).
func (e *testEnv) do(method, path string, body any, hdr map[string]string, auth bool) *http.Response {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if _, raw := body.([]byte); body != nil && !raw {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+e.token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func readJSON(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode: %v", err)
	}
}

func bodyString(resp *http.Response) string {
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func expect(t *testing.T, resp *http.Response, status int) {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("%s %s: status %d, want %d: %s", resp.Request.Method, resp.Request.URL, resp.StatusCode, status, bodyString(resp))
	}
}

func errCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	var b errorBody
	readJSON(t, resp, &b)
	return b.Error.Code
}

func TestAuthRequired(t *testing.T) {
	e := newTestEnv(t)
	expect(t, e.do("GET", "/api/fs/list?path=/", nil, nil, false), 401)
	resp := e.do("GET", "/api/fs/list?path=/", nil, map[string]string{"Authorization": "Bearer lc_wrong"}, false)
	expect(t, resp, 401)
	expect(t, e.do("GET", "/api/fs/list?path=/", nil, nil, true), 200)
	expect(t, e.do("GET", "/healthz", nil, nil, false), 200)
	expect(t, e.do("GET", "/api/info", nil, nil, false), 200)
	resp = e.do("PUT", "/api/fs/list", nil, nil, true)
	expect(t, resp, 405)
	if c := errCode(t, resp); c != "method_not_allowed" {
		t.Fatalf("code %s", c)
	}
	resp = e.do("GET", "/api/nope", nil, nil, true)
	expect(t, resp, 404)
	resp.Body.Close()
}

func TestLoginSessionCSRFAndRateLimit(t *testing.T) {
	e := newTestEnv(t)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	post := func(path string, body any, hdr map[string]string) *http.Response {
		j, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", e.ts.URL+path, bytes.NewReader(j))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	// A cross-site HTML form can only send form or text/plain bodies: refused
	// before the credentials are even looked at (login CSRF).
	formLike := `{"username":"alice","password":"correct horse","name":"="}`
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/auth/login", strings.NewReader(formLike))
	req.Header.Set("Content-Type", "text/plain")
	resp0, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, resp0, 415)
	resp0.Body.Close()
	expect(t, post("/api/auth/login", credentials{Username: "alice", Password: "correct horse"}, nil), 200)
	resp, _ := c.Get(e.ts.URL + "/api/me")
	expect(t, resp, 200)
	// Cookie auth without the CSRF header is refused for state changes.
	resp = post("/api/fs/mkdir", map[string]any{"path": "/x"}, nil)
	expect(t, resp, 403)
	resp = post("/api/fs/mkdir", map[string]any{"path": "/x"}, map[string]string{csrfHeader: "1"})
	expect(t, resp, 201)
	// App token via username/password.
	resp = post("/api/auth/token", credentials{Username: "alice", Password: "correct horse", Name: "phone"}, nil)
	expect(t, resp, 201)
	var tok struct{ Token string }
	readJSON(t, resp, &tok)
	if !strings.HasPrefix(tok.Token, "lc_") {
		t.Fatalf("token %q", tok.Token)
	}
	// Rate limit: 10 failures, then 429 even with the right password.
	for i := 0; i < 10; i++ {
		expect(t, post("/api/auth/login", credentials{Username: "alice", Password: "nope"}, nil), 401)
	}
	resp = post("/api/auth/login", credentials{Username: "alice", Password: "correct horse"}, nil)
	expect(t, resp, 429)
	if resp.Header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	// Logout revokes the session.
	resp = post("/api/auth/logout", nil, map[string]string{csrfHeader: "1"})
	expect(t, resp, 204)
	resp, _ = c.Get(e.ts.URL + "/api/me")
	expect(t, resp, 401)
}

func TestTokenRevocation(t *testing.T) {
	e := newTestEnv(t)
	resp := e.do("POST", "/api/auth/tokens", map[string]any{"name": "tmp"}, nil, true)
	expect(t, resp, 201)
	var out struct {
		Token string
		Info  store.Token
	}
	readJSON(t, resp, &out)
	other := *e
	other.token = out.Token
	expect(t, other.do("GET", "/api/me", nil, nil, true), 200)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/auth/tokens/%d", out.Info.ID), nil, nil, true), 204)
	expect(t, other.do("GET", "/api/me", nil, nil, true), 401)
}

func TestPathSafetyHTTP(t *testing.T) {
	e := newTestEnv(t)
	os.WriteFile(filepath.Join(e.outside, "secret.txt"), []byte("TOP SECRET"), 0o644)
	os.Symlink(filepath.Join(e.outside, "secret.txt"), filepath.Join(e.data, "link.txt"))
	os.Symlink("../outside", filepath.Join(e.data, "outdir"))
	e.write("pub/ok.txt", "ok")

	for _, p := range []string{"/../outside/secret.txt", "../outside/secret.txt", "/pub/../../outside/secret.txt", "%2e%2e/outside/secret.txt"} {
		resp := e.do("GET", "/api/fs/download?path="+p, nil, nil, true)
		if resp.StatusCode != 400 {
			t.Errorf("download %s: status %d, want 400", p, resp.StatusCode)
		}
		if strings.Contains(bodyString(resp), "SECRET") {
			t.Errorf("download %s leaked the secret", p)
		}
	}
	for _, p := range []string{"/link.txt", "/outdir/secret.txt"} {
		resp := e.do("GET", "/api/fs/download?path="+url.QueryEscape(p), nil, nil, true)
		if resp.StatusCode != 403 {
			t.Errorf("download %s: status %d, want 403", p, resp.StatusCode)
		}
		if strings.Contains(bodyString(resp), "SECRET") {
			t.Errorf("download %s leaked the secret", p)
		}
	}
	expect(t, e.do("GET", "/api/fs/list?path=/outdir", nil, nil, true), 403)
	resp := e.do("POST", "/api/fs/move", map[string]any{"from": "/pub/ok.txt", "to": "/../ok.txt"}, nil, true)
	expect(t, resp, 400)
	resp = e.do("POST", "/api/fs/move", map[string]any{"from": "/pub/ok.txt", "to": "/outdir/ok.txt"}, nil, true)
	expect(t, resp, 403)
	if _, err := os.Stat(filepath.Join(e.outside, "ok.txt")); err == nil {
		t.Fatal("file moved outside the root")
	}
	resp = e.do("POST", "/api/uploads", map[string]any{"path": "/outdir/x.bin", "size": 3}, nil, true)
	if resp.StatusCode != 403 {
		t.Fatalf("upload through escaping link: %d", resp.StatusCode)
	}
	resp.Body.Close()
	// The listing hides escaping links.
	var list struct{ Entries []files.Entry }
	readJSON(t, e.do("GET", "/api/fs/list?path=/", nil, nil, true), &list)
	for _, x := range list.Entries {
		if x.Name == "link.txt" || x.Name == "outdir" {
			t.Errorf("listing shows escaping link %s", x.Name)
		}
	}
	// WebDAV is confined too.
	req, _ := http.NewRequest("GET", e.ts.URL+"/dav/outdir/secret.txt", nil)
	req.SetBasicAuth("alice", "correct horse")
	r2, _ := http.DefaultClient.Do(req)
	if r2.StatusCode == 200 || strings.Contains(bodyString(r2), "SECRET") {
		t.Fatalf("webdav escaped: %d", r2.StatusCode)
	}
}

func TestRangeRequests(t *testing.T) {
	e := newTestEnv(t)
	content := make([]byte, 10000)
	for i := range content {
		content[i] = byte(i % 251)
	}
	e.write("media/video.mp4", string(content))
	path := "/api/fs/download?path=" + url.QueryEscape("/media/video.mp4")

	resp := e.do("GET", path, nil, nil, true)
	expect(t, resp, 200)
	if resp.Header.Get("Accept-Ranges") != "bytes" || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("headers: %v", resp.Header)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("disposition %q", resp.Header.Get("Content-Disposition"))
	}
	etag := resp.Header.Get("ETag")
	resp.Body.Close()

	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=1000-1999"}, true)
	expect(t, resp, 206)
	if cr := resp.Header.Get("Content-Range"); cr != "bytes 1000-1999/10000" {
		t.Errorf("Content-Range %q", cr)
	}
	if b := bodyString(resp); b != string(content[1000:2000]) {
		t.Error("wrong range body")
	}
	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=-100"}, true)
	expect(t, resp, 206)
	if b := bodyString(resp); b != string(content[9900:]) {
		t.Error("wrong suffix range")
	}
	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=9990-"}, true)
	expect(t, resp, 206)
	if b := bodyString(resp); len(b) != 10 {
		t.Errorf("open range len %d", len(b))
	}
	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=20000-"}, true)
	expect(t, resp, 416)
	resp.Body.Close()
	// If-Range with a matching ETag gives a range, a stale one the full body.
	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=0-9", "If-Range": etag}, true)
	expect(t, resp, 206)
	resp.Body.Close()
	resp = e.do("GET", path, nil, map[string]string{"Range": "bytes=0-9", "If-Range": `"stale"`}, true)
	expect(t, resp, 200)
	resp.Body.Close()
	// HEAD works (players probe with it).
	resp = e.do("HEAD", path, nil, nil, true)
	expect(t, resp, 200)
	if resp.ContentLength != 10000 {
		t.Errorf("HEAD length %d", resp.ContentLength)
	}
	// inline=1 sets inline disposition; HTML gets a sandbox CSP.
	e.write("page.html", "<script>alert(1)</script>")
	resp = e.do("GET", "/api/fs/download?inline=1&path=/page.html", nil, nil, true)
	expect(t, resp, 200)
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("inline headers: %v", resp.Header)
	}
	resp.Body.Close()
}

type uploadResp struct {
	files.Upload
	Error *struct{ Code string }
}

func (e *testEnv) putChunk(id string, offset int64, data []byte) *http.Response {
	return e.do("PUT", "/api/uploads/"+id, data, map[string]string{"Upload-Offset": fmt.Sprint(offset)}, true)
}

func TestChunkedUploadHTTP(t *testing.T) {
	e := newTestEnv(t)
	e.write("in/.keep", "")
	data := bytes.Repeat([]byte("lite-cloud!"), 300_000) // 3.3 MB
	resp := e.do("POST", "/api/uploads", map[string]any{"path": "/in/file.bin", "size": len(data)}, nil, true)
	expect(t, resp, 201)
	var up files.Upload
	readJSON(t, resp, &up)
	if up.ChunkSize != files.ChunkSize || up.Offset != 0 {
		t.Fatalf("create: %+v", up)
	}
	const chunk = 1 << 20
	// First chunk.
	resp = e.putChunk(up.ID, 0, data[:chunk])
	expect(t, resp, 200)
	readJSON(t, resp, &up)

	// Interrupted chunk: raw connection, Content-Length promises 1 MiB, we
	// send 100 KB and hang up.
	u, _ := url.Parse(e.ts.URL)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "PUT /api/uploads/%s HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nUpload-Offset: %d\r\nContent-Length: %d\r\n\r\n",
		up.ID, e.token, chunk, chunk)
	conn.Write(data[chunk : chunk+100_000])
	conn.Close()
	// Wait until the server has noticed and rolled back.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var st files.Upload
		resp = e.do("GET", "/api/uploads/"+up.ID, nil, nil, true)
		readJSON(t, resp, &st)
		if st.Offset != chunk {
			t.Fatalf("offset after interruption = %d", st.Offset)
		}
		fi, _ := os.Stat(filepath.Join(e.srv.cfg.UploadDir, up.ID+".part"))
		if fi != nil && fi.Size() == chunk {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("partial chunk was not rolled back")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Resending at a wrong offset gives 409 with the current offset.
	resp = e.putChunk(up.ID, 0, data[:chunk])
	expect(t, resp, 409)
	var mm struct {
		Error  struct{ Code string }
		Upload files.Upload
	}
	readJSON(t, resp, &mm)
	if mm.Error.Code != "offset_mismatch" || mm.Upload.Offset != chunk {
		t.Fatalf("mismatch body %+v", mm)
	}
	// Missing Content-Length (chunked transfer) is refused.
	req, _ := http.NewRequest("PUT", e.ts.URL+"/api/uploads/"+up.ID, io.NopCloser(bytes.NewReader(data[:10])))
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("Upload-Offset", fmt.Sprint(chunk))
	req.ContentLength = -1
	r2, _ := http.DefaultClient.Do(req)
	expect(t, r2, 411)
	// Resume: listing shows it, then send the rest.
	var ul struct{ Uploads []files.Upload }
	readJSON(t, e.do("GET", "/api/uploads", nil, nil, true), &ul)
	if len(ul.Uploads) != 1 || ul.Uploads[0].Offset != chunk {
		t.Fatalf("list: %+v", ul)
	}
	off := int64(chunk)
	for off < int64(len(data)) {
		end := min(off+chunk, int64(len(data)))
		resp = e.putChunk(up.ID, off, data[off:end])
		expect(t, resp, 200)
		readJSON(t, resp, &up)
		off = up.Offset
	}
	if !up.Done || up.Entry == nil || up.Entry.Path != "/in/file.bin" {
		t.Fatalf("final: %+v", up)
	}
	got, _ := os.ReadFile(filepath.Join(e.data, "in/file.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("content mismatch")
	}
	// Status stays queryable after completion.
	var st files.Upload
	readJSON(t, e.do("GET", "/api/uploads/"+up.ID, nil, nil, true), &st)
	if !st.Done {
		t.Fatal("done status lost")
	}
	// Conflict on create.
	resp = e.do("POST", "/api/uploads", map[string]any{"path": "/in/file.bin", "size": 1}, nil, true)
	expect(t, resp, 409)
	if c := errCode(t, resp); c != "exists" {
		t.Fatalf("code %s", c)
	}
}

func TestUploadConflictAtFinish(t *testing.T) {
	e := newTestEnv(t)
	resp := e.do("POST", "/api/uploads", map[string]any{"path": "/a.txt", "size": 3}, nil, true)
	var up files.Upload
	readJSON(t, resp, &up)
	e.write("a.txt", "someone else") // appears over SMB meanwhile
	resp = e.putChunk(up.ID, 0, []byte("abc"))
	expect(t, resp, 409)
	resp = e.do("POST", "/api/uploads/"+up.ID+"/complete", map[string]any{"overwrite": true}, nil, true)
	expect(t, resp, 200)
	readJSON(t, resp, &up)
	if !up.Done {
		t.Fatal("not done")
	}
	if b, _ := os.ReadFile(filepath.Join(e.data, "a.txt")); string(b) != "abc" {
		t.Fatalf("content %q", b)
	}
}

type shareResp struct {
	Token       string
	URL         string
	HasPassword bool `json:"has_password"`
}

func (e *testEnv) share(body map[string]any) shareResp {
	e.t.Helper()
	resp := e.do("POST", "/api/shares", body, nil, true)
	expect(e.t, resp, 201)
	var s shareResp
	readJSON(e.t, resp, &s)
	return s
}

func (e *testEnv) public(method, path string, hdr map[string]string) *http.Response {
	return e.do(method, path, nil, hdr, false)
}

func TestShareFolderScoping(t *testing.T) {
	e := newTestEnv(t)
	e.write("shared/a.txt", "A")
	e.write("shared/sub/b.txt", "B")
	e.write("private/secret.txt", "SECRET")
	os.Symlink("../private/secret.txt", filepath.Join(e.data, "shared/sneaky.txt")) // inside data root, outside share
	os.Symlink("../private", filepath.Join(e.data, "shared/sneakydir"))
	sh := e.share(map[string]any{"path": "/shared"})
	if len(sh.Token) < 22 || sh.URL != "http://cloud.test/s/"+sh.Token {
		t.Fatalf("share %+v", sh)
	}
	base := "/s/" + sh.Token
	expect(t, e.public("GET", base, nil), 200)
	var list struct{ Entries []files.Entry }
	readJSON(t, e.public("GET", base+"/list?path=/", nil), &list)
	names := []string{}
	for _, x := range list.Entries {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "sub,a.txt" {
		t.Fatalf("share listing %v", names)
	}
	resp := e.public("GET", base+"/file?path=/sub/b.txt", nil)
	expect(t, resp, 200)
	if bodyString(resp) != "B" {
		t.Fatal("wrong file")
	}
	for _, p := range []string{"/../private/secret.txt", "/sneaky.txt", "/sneakydir/secret.txt", "../private/secret.txt"} {
		resp := e.public("GET", base+"/file?path="+url.QueryEscape(p), nil)
		b := bodyString(resp)
		if resp.StatusCode == 200 || strings.Contains(b, "SECRET") {
			t.Errorf("share escaped via %s: %d", p, resp.StatusCode)
		}
	}
	if resp := e.public("GET", base+"/list?path=/sneakydir", nil); resp.StatusCode == 200 {
		t.Error("share listed a folder outside itself")
	}
	// Zip contains only the share.
	resp = e.public("GET", base+"/zip", nil)
	expect(t, resp, 200)
	zb, _ := io.ReadAll(resp.Body)
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		t.Fatal(err)
	}
	var zn []string
	for _, f := range zr.File {
		zn = append(zn, f.Name)
		if strings.Contains(f.Name, "secret") {
			t.Errorf("zip contains %s", f.Name)
		}
	}
	if !strings.Contains(strings.Join(zn, ","), "shared/sub/b.txt") {
		t.Errorf("zip entries %v", zn)
	}
	// Share links cannot be used for the authenticated API, and are read-only.
	expect(t, e.public("POST", base+"/file?path=/a.txt", nil), 405)
	expect(t, e.public("GET", "/api/fs/list?path=/", nil), 401)
	// Revoked links stop working.
	expect(t, e.do("DELETE", "/api/shares/"+sh.Token, nil, nil, true), 204)
	expect(t, e.public("GET", base+"/list?path=/", nil), 404)
	expect(t, e.public("GET", base, nil), 404)
}

func TestShareFileScoping(t *testing.T) {
	e := newTestEnv(t)
	e.write("docs/report.pdf", "PDF")
	e.write("docs/other.txt", "OTHER")
	sh := e.share(map[string]any{"path": "/docs/report.pdf"})
	base := "/s/" + sh.Token
	resp := e.public("GET", base+"/file", nil)
	expect(t, resp, 200)
	if bodyString(resp) != "PDF" {
		t.Fatal("wrong content")
	}
	for _, p := range []string{"/other.txt", "other.txt", "/../other.txt"} {
		resp := e.public("GET", base+"/file?path="+url.QueryEscape(p), nil)
		if resp.StatusCode == 200 {
			t.Errorf("file share served %s", p)
		}
		resp.Body.Close()
	}
	resp = e.public("GET", base+"/list?path=/", nil)
	if resp.StatusCode == 200 {
		t.Error("file share can list its folder")
	}
	resp.Body.Close()
	var info struct {
		Type  string
		Entry files.Entry
	}
	readJSON(t, e.public("GET", base+"/info", nil), &info)
	if info.Type != "file" || info.Entry.Name != "report.pdf" {
		t.Errorf("info %+v", info)
	}
	// Range works on share downloads too.
	resp = e.public("GET", base+"/file", map[string]string{"Range": "bytes=1-1"})
	expect(t, resp, 206)
	if bodyString(resp) != "D" {
		t.Error("range on share")
	}
}

func TestShareExpiry(t *testing.T) {
	e := newTestEnv(t)
	e.write("f.txt", "hi")
	sh := e.share(map[string]any{"path": "/f.txt", "expires_in": 3600})
	base := "/s/" + sh.Token
	expect(t, e.public("GET", base+"/file", nil), 200)
	// Move the server clock past the expiry.
	e.srv.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	resp := e.public("GET", base+"/file", nil)
	expect(t, resp, 410)
	if c := errCode(t, resp); c != "share_expired" {
		t.Fatalf("code %s", c)
	}
	expect(t, e.public("GET", base, nil), 410)
	expect(t, e.public("GET", base+"/info", nil), 410)
	// Expiry in the past is refused at creation.
	e.srv.now = time.Now
	resp = e.do("POST", "/api/shares", map[string]any{"path": "/f.txt", "expires_at": time.Now().Add(-time.Minute)}, nil, true)
	expect(t, resp, 400)
}

func TestSharePassword(t *testing.T) {
	e := newTestEnv(t)
	e.write("album/p.jpg", "JPEG")
	sh := e.share(map[string]any{"path": "/album", "password": "s3cret!"})
	if !sh.HasPassword {
		t.Fatal("has_password false")
	}
	base := "/s/" + sh.Token
	resp := e.public("GET", base+"/list?path=/", nil)
	expect(t, resp, 401)
	if c := errCode(t, resp); c != "share_locked" {
		t.Fatalf("code %s", c)
	}
	var info map[string]any
	readJSON(t, e.public("GET", base+"/info", nil), &info)
	if info["unlocked"] != false || info["entry"] != nil {
		t.Fatalf("locked info leaks: %v", info)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	unlock := func(pw string) *http.Response {
		j, _ := json.Marshal(map[string]string{"password": pw})
		resp, err := c.Post(e.ts.URL+base+"/unlock", "application/json", bytes.NewReader(j))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	expect(t, unlock("wrong"), 401)
	expect(t, unlock("s3cret!"), 204)
	resp, _ = c.Get(e.ts.URL + base + "/file?path=/p.jpg")
	expect(t, resp, 200)
	if bodyString(resp) != "JPEG" {
		t.Fatal("content")
	}
	// The unlock cookie is bound to this share only.
	sh2 := e.share(map[string]any{"path": "/album", "password": "other-pass"})
	resp, _ = c.Get(e.ts.URL + "/s/" + sh2.Token + "/list?path=/")
	expect(t, resp, 401)
	// A forged cookie does not work.
	req, _ := http.NewRequest("GET", e.ts.URL+base+"/list?path=/", nil)
	req.AddCookie(&http.Cookie{Name: shareCookieName(sh.Token), Value: fmt.Sprintf("%d.forged", time.Now().Add(time.Hour).Unix())})
	r2, _ := http.DefaultClient.Do(req)
	expect(t, r2, 401)
	// Password guessing is rate limited.
	for i := 0; i < 10; i++ {
		unlock("guess").Body.Close()
	}
	expect(t, unlock("s3cret!"), 429)
}

func TestFileOpsAndTrashHTTP(t *testing.T) {
	e := newTestEnv(t)
	e.write("a/one.txt", "1")
	expect(t, e.do("POST", "/api/fs/mkdir", map[string]any{"path": "/b"}, nil, true), 201)
	expect(t, e.do("POST", "/api/fs/mkdir", map[string]any{"path": "/b"}, nil, true), 409)
	expect(t, e.do("POST", "/api/fs/mkdir", map[string]any{"path": "/x/y/z", "parents": true}, nil, true), 201)
	expect(t, e.do("POST", "/api/fs/move", map[string]any{"from": "/a/one.txt", "to": "/b/uno.txt"}, nil, true), 200)
	var st files.Entry
	readJSON(t, e.do("GET", "/api/fs/stat?path=/b/uno.txt", nil, nil, true), &st)
	if st.Type != "file" || st.Size != 1 || st.Mime != "text/plain; charset=utf-8" {
		t.Fatalf("stat %+v", st)
	}
	resp := e.do("POST", "/api/fs/delete", map[string]any{"path": "/b"}, nil, true)
	expect(t, resp, 200)
	var del struct{ Trashed []files.TrashItem }
	readJSON(t, resp, &del)
	expect(t, e.do("GET", "/api/fs/stat?path=/b", nil, nil, true), 404)
	resp = e.do("GET", "/api/trash", nil, nil, true)
	var tr struct{ Items []files.TrashItem }
	readJSON(t, resp, &tr)
	if len(tr.Items) != 1 || tr.Items[0].Path != "/b" || tr.Items[0].Type != "dir" {
		t.Fatalf("trash %+v", tr)
	}
	expect(t, e.do("POST", "/api/trash/"+del.Trashed[0].ID+"/restore", nil, nil, true), 200)
	expect(t, e.do("GET", "/api/fs/stat?path=/b/uno.txt", nil, nil, true), 200)
	expect(t, e.do("POST", "/api/fs/delete", map[string]any{"path": "/"}, nil, true), 400)
	// Files added outside the server (e.g. over SMB) show up immediately.
	e.write("from-smb.txt", "hello")
	var list struct{ Entries []files.Entry }
	readJSON(t, e.do("GET", "/api/fs/list?path=/", nil, nil, true), &list)
	found := false
	for _, x := range list.Entries {
		found = found || x.Name == "from-smb.txt"
	}
	if !found {
		t.Fatal("externally added file not listed")
	}
}

func TestSearchStream(t *testing.T) {
	e := newTestEnv(t)
	e.write("Music/Holiday Song.mp3", "x")
	e.write("Music/other.mp3", "x")
	e.write("Photos/holiday/beach.jpg", "x")
	e.write("docs/notes.txt", "x")
	resp := e.do("GET", "/api/fs/search?path=/&q=holiday", nil, nil, true)
	expect(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Fatalf("content type %s", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	var paths []string
	var done map[string]any
	for sc.Scan() {
		var line struct {
			Entry *files.Entry
			Done  bool
			Count int
		}
		json.Unmarshal(sc.Bytes(), &line)
		if line.Entry != nil {
			paths = append(paths, line.Entry.Path)
		}
		if line.Done {
			json.Unmarshal(sc.Bytes(), &done)
		}
	}
	resp.Body.Close()
	if strings.Join(paths, ",") != "/Music/Holiday Song.mp3,/Photos/holiday" || done["count"].(float64) != 2 {
		t.Fatalf("search results %v %v", paths, done)
	}
	// Multiple terms must all match; limit truncates.
	resp = e.do("GET", "/api/fs/search?path=/Music&q=mp3&limit=1", nil, nil, true)
	b := bodyString(resp)
	if !strings.Contains(b, `"truncated":true`) {
		t.Fatalf("limit: %s", b)
	}
}

func TestWebDAV(t *testing.T) {
	e := newTestEnv(t)
	e.write("dav/hello.txt", "hi")
	req, _ := http.NewRequest("PROPFIND", e.ts.URL+"/dav/dav/", nil)
	req.Header.Set("Depth", "1")
	resp, _ := http.DefaultClient.Do(req)
	expect(t, resp, 401)
	req, _ = http.NewRequest("PROPFIND", e.ts.URL+"/dav/dav/", nil)
	req.Header.Set("Depth", "1")
	req.SetBasicAuth("alice", "correct horse")
	resp, _ = http.DefaultClient.Do(req)
	expect(t, resp, 207)
	if !strings.Contains(bodyString(resp), "hello.txt") {
		t.Fatal("propfind missing file")
	}
	// App token as the password; PUT then DELETE (goes to trash).
	req, _ = http.NewRequest("PUT", e.ts.URL+"/dav/dav/new.txt", strings.NewReader("new"))
	req.SetBasicAuth("alice", e.token)
	resp, _ = http.DefaultClient.Do(req)
	expect(t, resp, 201)
	req, _ = http.NewRequest("DELETE", e.ts.URL+"/dav/dav/new.txt", nil)
	req.SetBasicAuth("alice", e.token)
	resp, _ = http.DefaultClient.Do(req)
	expect(t, resp, 204)
	items, _ := e.srv.fs.ListTrash()
	if len(items) != 1 || items[0].Name != "new.txt" {
		t.Fatalf("webdav delete not in trash: %+v", items)
	}
	req, _ = http.NewRequest("GET", e.ts.URL+"/dav/dav/hello.txt", nil)
	req.SetBasicAuth("alice", "wrong")
	resp, _ = http.DefaultClient.Do(req)
	expect(t, resp, 401)
}

func TestWebUIServed(t *testing.T) {
	e := newTestEnv(t)
	resp := e.public("GET", "/", nil)
	expect(t, resp, 200)
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("no CSP on UI")
	}
	if !strings.Contains(bodyString(resp), "/static/app.js") {
		t.Error("index.html")
	}
	for _, f := range []string{"app.js", "share.js", "theme.js", "app.css", "icon.svg"} {
		expect(t, e.public("GET", "/static/"+f, nil), 200)
	}
}

func TestBranding(t *testing.T) {
	e := newTestEnv(t)
	info := func() map[string]any {
		var m map[string]any
		readJSON(t, e.do("GET", "/api/info", nil, nil, false), &m)
		return m
	}
	if m := info(); m["name"] != "lite-cloud" || m["accent"] != "default" {
		t.Fatalf("defaults: %v", m)
	}
	if css := bodyString(e.do("GET", "/brand.css", nil, nil, false)); strings.Contains(css, "--primary") {
		t.Fatalf("default brand.css sets colours: %s", css)
	}

	// Signed-out users can't change it; bad values are refused.
	expect(t, e.do("PUT", "/api/settings/branding", map[string]any{"name": "x"}, nil, false), 401)
	expect(t, e.do("PUT", "/api/settings/branding", map[string]any{"accent": "chartreuse"}, nil, true), 400)
	expect(t, e.do("PUT", "/api/settings/branding", map[string]any{"name": strings.Repeat("n", 41)}, nil, true), 400)

	resp := e.do("PUT", "/api/settings/branding", map[string]any{"name": "  Smith  <Family>  Cloud ", "accent": "blue"}, nil, true)
	expect(t, resp, 200)
	resp.Body.Close()
	if m := info(); m["name"] != "Smith <Family> Cloud" || m["accent"] != "blue" {
		t.Fatalf("after change: %v", m)
	}
	css := e.do("GET", "/brand.css", nil, nil, false)
	etag := css.Header.Get("ETag")
	if body := bodyString(css); !strings.Contains(body, "--primary: oklch(0.546") || !strings.Contains(body, `data-theme="dark"`) {
		t.Fatalf("brand.css: %s", body)
	}
	expect(t, e.do("GET", "/brand.css", nil, map[string]string{"If-None-Match": etag}, false), 304)
	if page := bodyString(e.do("GET", "/", nil, nil, false)); !strings.Contains(page, "<title>Smith &lt;Family&gt; Cloud</title>") || !strings.Contains(page, `href="/brand.css"`) {
		t.Fatalf("index title not branded / escaped:\n%s", page)
	}

	// Custom colour: a light colour gets dark text.
	resp = e.do("PUT", "/api/settings/branding", map[string]any{"accent": "#FFD700"}, nil, true)
	expect(t, resp, 200)
	resp.Body.Close()
	if body := bodyString(e.do("GET", "/brand.css", nil, nil, false)); !strings.Contains(body, "--primary: #ffd700; --primary-foreground: oklch(0.21") {
		t.Fatalf("custom brand.css: %s", body)
	}

	// Empty strings reset; the settings survive a restart (a new Server on the same store).
	resp = e.do("PUT", "/api/settings/branding", map[string]any{"name": ""}, nil, true)
	expect(t, resp, 200)
	resp.Body.Close()
	if m := info(); m["name"] != "lite-cloud" || m["accent"] != "#ffd700" {
		t.Fatalf("after reset: %v", m)
	}
	s2, err := New(e.srv.cfg, e.srv.store, e.srv.fs, e.srv.log)
	if err != nil {
		t.Fatal(err)
	}
	if b := s2.branding(); b.Accent != "#ffd700" || b.Name != "lite-cloud" {
		t.Fatalf("not persisted: %+v", b)
	}
}

// The web app manifest follows the branding, and the service worker and share
// target are served from the root, where the PWA needs them.
func TestPWA(t *testing.T) {
	e := newTestEnv(t)
	manifest := func() map[string]any {
		resp := e.do("GET", "/manifest.webmanifest", nil, nil, false)
		expect(t, resp, 200)
		if ct := resp.Header.Get("Content-Type"); ct != "application/manifest+json" {
			t.Fatalf("manifest content type %q", ct)
		}
		var m map[string]any
		readJSON(t, resp, &m)
		return m
	}
	m := manifest()
	if m["name"] != "lite-cloud" || m["short_name"] != "lite-cloud" || m["theme_color"] != "#18181b" ||
		m["display"] != "standalone" || m["start_url"] != "/" || m["scope"] != "/" {
		t.Fatalf("default manifest: %v", m)
	}
	st, _ := m["share_target"].(map[string]any)
	if st["action"] != "/share-target" || st["method"] != "POST" || st["enctype"] != "multipart/form-data" {
		t.Fatalf("share_target: %v", st)
	}
	// Every icon it lists is served, and there is a maskable one.
	maskable := false
	for _, ic := range m["icons"].([]any) {
		ic := ic.(map[string]any)
		maskable = maskable || ic["purpose"] == "maskable"
		resp := e.do("GET", ic["src"].(string), nil, nil, false)
		expect(t, resp, 200)
		resp.Body.Close()
	}
	if !maskable {
		t.Fatal("no maskable icon")
	}

	// Branding changes show up in the manifest.
	resp := e.do("PUT", "/api/settings/branding", map[string]any{"name": "The Smith Family Cloud", "accent": "teal"}, nil, true)
	expect(t, resp, 200)
	resp.Body.Close()
	if m := manifest(); m["name"] != "The Smith Family Cloud" || m["short_name"] != "The Smith Fa" || m["theme_color"] != "#009689" {
		t.Fatalf("branded manifest: %v", m)
	}
	resp = e.do("PUT", "/api/settings/branding", map[string]any{"accent": "#ABCDEF"}, nil, true)
	expect(t, resp, 200)
	resp.Body.Close()
	if m := manifest(); m["theme_color"] != "#abcdef" {
		t.Fatalf("custom colour manifest: %v", m)
	}

	// The index page links the manifest and allows the worker; the share page doesn't link it.
	page := e.do("GET", "/", nil, nil, false)
	if csp := page.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "worker-src 'self'") || !strings.Contains(csp, "manifest-src 'self'") {
		t.Fatalf("CSP: %s", csp)
	}
	if body := bodyString(page); !strings.Contains(body, `<link rel="manifest" href="/manifest.webmanifest">`) {
		t.Fatalf("index does not link the manifest:\n%s", body)
	}
	share, _ := webFS.ReadFile("web/share.html")
	if strings.Contains(string(share), "manifest") {
		t.Fatal("share.html links the manifest")
	}

	// The service worker is served at the root as JavaScript, never cached stale.
	sw := e.do("GET", "/sw.js", nil, nil, false)
	expect(t, sw, 200)
	if ct := sw.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("sw.js content type %q", ct)
	}
	if sw.Header.Get("Service-Worker-Allowed") != "/" || sw.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js headers: %v", sw.Header)
	}
	if body := bodyString(sw); !strings.Contains(body, "/share-target") {
		t.Fatal("sw.js does not handle the share target")
	}

	// A share that reaches the server (no service worker) lands on the app with a note.
	resp = e.do("POST", "/share-target", "", map[string]string{"Content-Type": "multipart/form-data; boundary=x"}, false)
	expect(t, resp, 200)
	resp.Body.Close()
	if u := resp.Request.URL; u.Path != "/" || u.Query().Get("share-target") != "failed" {
		t.Fatalf("share-target fallback went to %s", u)
	}
}

// Failed logins lock out the client address quickly, but a username only after
// many failures, so one attacker can't lock a user out of the web UI.
func TestLoginLimitPerAddressAndUser(t *testing.T) {
	e := newTestEnv(t)
	e.srv.cfg.TrustedProxies = []string{"127.0.0.1", "::1"}
	if err := e.srv.cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	login := func(ip, pw string) int {
		resp := e.do("POST", "/api/auth/login", credentials{Username: "alice", Password: pw}, map[string]string{"X-Forwarded-For": ip}, false)
		resp.Body.Close()
		return resp.StatusCode
	}
	for i := 0; i < 10; i++ {
		if c := login("203.0.113.1", "wrong"); c != 401 {
			t.Fatalf("attempt %d: %d", i, c)
		}
	}
	if c := login("203.0.113.1", "correct horse"); c != 429 {
		t.Fatalf("attacker address not blocked: %d", c)
	}
	if c := login("198.51.100.7", "correct horse"); c != 200 {
		t.Fatalf("the real user is locked out: %d", c)
	}
	// Guessing spread over many addresses still hits the per-username limit.
	for i := 0; i < 50; i++ {
		login(fmt.Sprintf("192.0.2.%d", i), "wrong")
	}
	if c := login("198.51.100.8", "correct horse"); c != 429 {
		t.Fatalf("no per-username limit: %d", c)
	}
}

// Files read over WebDAV are sandboxed like downloads: HTML can't run scripts
// on the web UI's origin.
func TestDavFilesSandboxed(t *testing.T) {
	e := newTestEnv(t)
	e.write("page.html", "<script>alert(1)</script>")
	req, _ := http.NewRequest("GET", e.ts.URL+"/dav/page.html", nil)
	req.SetBasicAuth("alice", "correct horse")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, resp, 200)
	resp.Body.Close()
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Fatalf("CSP = %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("no nosniff")
	}
}

// The update check reads GitHub's release list, ignores drafts, pre-releases
// and tags of other components, and reports the newest server release.
func TestUpdateCheck(t *testing.T) {
	e := newTestEnv(t)
	old := Version
	Version = "v0.1.0"
	t.Cleanup(func() { Version = old })
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.UserAgent(), "lite-cloud/") {
			t.Errorf("User-Agent %q", r.UserAgent())
		}
		io.WriteString(w, `[
			{"tag_name":"server-v0.3.0-rc1","html_url":"https://github.com/x/rc","prerelease":true},
			{"tag_name":"server-v0.4.0","html_url":"https://github.com/x/draft","draft":true},
			{"tag_name":"android-v9.0.0","html_url":"https://github.com/x/android"},
			{"tag_name":"server-v0.2.10","html_url":"https://github.com/3ig/lite-cloud/releases/tag/server-v0.2.10"},
			{"tag_name":"server-v0.2.9","html_url":"https://github.com/x/old"},
			{"tag_name":"server-v0.1.0","html_url":"https://github.com/x/current"}
		]`)
	}))
	t.Cleanup(gh.Close)
	e.srv.update.url = gh.URL

	type status struct {
		Enabled   bool       `json:"enabled"`
		Current   string     `json:"current"`
		Latest    *string    `json:"latest"`
		Available bool       `json:"available"`
		URL       *string    `json:"url"`
		CheckedAt *time.Time `json:"checked_at"`
	}
	get := func() status {
		resp := e.do("GET", "/api/update", nil, nil, true)
		expect(t, resp, 200)
		var st status
		readJSON(t, resp, &st)
		return st
	}
	if st := get(); !st.Enabled || st.Latest != nil || st.Available || st.CheckedAt != nil {
		t.Fatalf("before the first check: %+v", st)
	}
	if err := e.srv.checkForUpdate(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := get()
	if st.Latest == nil || *st.Latest != "v0.2.10" || !st.Available || st.CheckedAt == nil ||
		st.URL == nil || *st.URL != "https://github.com/3ig/lite-cloud/releases/tag/server-v0.2.10" {
		t.Fatalf("after the check: %+v", st)
	}
	// Already on the newest version (or newer): nothing to offer.
	Version = "v0.2.10"
	if st := get(); st.Available {
		t.Fatalf("offered the running version: %+v", st)
	}
	// Turned off in the config, or a development build: no check at all.
	off := false
	e.srv.cfg.UpdateCheck = &off
	if st := get(); st.Enabled {
		t.Fatal("still enabled with update_check = false")
	}
	// Needs a credential like every other API call.
	resp := e.do("GET", "/api/update", nil, nil, false)
	expect(t, resp, 401)
	resp.Body.Close()
}

func TestParseVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v0.2.10", "v0.2.9", 1}, {"v1.0.0", "v0.99.99", 1}, {"v1.0.0", "v1.0.0", 0},
		{"v1.0.0-rc1", "v1.0.0", -1}, {"v1.0.1-rc1", "v1.0.0", 1},
	} {
		if got := compareVersions(parseVersion(c.a), parseVersion(c.b)); got != c.want {
			t.Errorf("compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, bad := range []string{"dev", "1.2.3", "v1.2", "v1.2.x", "v1.-2.3"} {
		if parseVersion(bad) != nil {
			t.Errorf("parseVersion(%q) accepted", bad)
		}
	}
}

// Disk usage reports the filesystem holding the served folder.
func TestDiskUsage(t *testing.T) {
	e := newTestEnv(t)
	resp := e.do("GET", "/api/fs/usage", nil, nil, true)
	expect(t, resp, 200)
	var u struct{ Total, Used, Free uint64 }
	readJSON(t, resp, &u)
	if u.Total == 0 || u.Used > u.Total || u.Free > u.Total || u.Used+u.Free > u.Total {
		t.Fatalf("implausible usage: %+v", u)
	}
	resp = e.do("GET", "/api/fs/usage", nil, nil, false)
	expect(t, resp, 401)
	resp.Body.Close()
}

// A shared link carries Open Graph tags for chat apps, which must never give
// away what a protected or expired link points to.
func TestSharePreview(t *testing.T) {
	e := newTestEnv(t)
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	e.write(`trip/a "b" <c>.png`, img.String())
	e.write("trip/notes.txt", "hello")
	e.write("docs/report.pdf", strings.Repeat("x", 2048))

	page := func(sh shareResp, status int) string {
		resp := e.public("GET", "/s/"+sh.Token, nil)
		expect(t, resp, status)
		return bodyString(resp)
	}
	has := func(body string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("missing %s in:\n%s", w, body)
			}
		}
	}
	preview := func(sh shareResp, want string) {
		t.Helper()
		resp := e.public("GET", "/s/"+sh.Token+"/preview", nil)
		expect(t, resp, 200)
		resp.Body.Close()
		if ct := resp.Header.Get("Content-Type"); ct != want {
			t.Errorf("preview is %s, want %s", ct, want)
		}
	}

	photo := e.share(map[string]any{"path": `/trip/a "b" <c>.png`})
	has(page(photo, 200), `property="og:title" content="a &#34;b&#34; &lt;c&gt;.png"`, "Photo · ",
		`content="http://cloud.test/s/`+photo.Token+`/preview"`, "summary_large_image")
	preview(photo, "image/jpeg")

	folder := e.share(map[string]any{"path": "/trip"})
	has(page(folder, 200), `content="trip"`, "Folder · 2 items · Shared via lite-cloud")
	preview(folder, "image/jpeg")

	pdf := e.share(map[string]any{"path": "/docs/report.pdf"})
	has(page(pdf, 200), "PDF file · 2.0 KB", `content="summary"`)
	preview(pdf, "image/png")

	locked := e.share(map[string]any{"path": "/trip", "password": "s3cret!"})
	b := page(locked, 200)
	has(b, "Password-protected link")
	if strings.Contains(b, "trip") || strings.Contains(b, "items") {
		t.Error("protected link gives away its content")
	}
	preview(locked, "image/png")

	gone := e.share(map[string]any{"path": "/docs/report.pdf", "expires_in": 60})
	e.srv.now = func() time.Time { return time.Now().Add(time.Hour) }
	b = page(gone, 410)
	has(b, "Link not available")
	if strings.Contains(b, "report") {
		t.Error("expired link gives away its name")
	}
	expect(t, e.public("GET", "/s/"+gone.Token+"/preview", nil), 410)
}
