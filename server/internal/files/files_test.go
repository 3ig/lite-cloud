package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type env struct {
	fs      *FS
	base    string // contains data/, trash/, uploads/, outside/
	data    string
	outside string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	e := &env{base: base, data: filepath.Join(base, "data"), outside: filepath.Join(base, "outside")}
	for _, d := range []string{"data", "trash", "uploads", "outside"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f, err := New(e.data, filepath.Join(base, "trash"), filepath.Join(base, "uploads"), 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	e.fs = f
	return e
}

func (e *env) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(e.data, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClean(t *testing.T) {
	ok := map[string]string{"": ".", "/": ".", "a": "a", "/a/b/": "a/b", "a//b": "a/b", "./a": "a", "/a/./b": "a/b"}
	for in, want := range ok {
		got, err := Clean(in)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"..", "/..", "../x", "a/../../etc", "/a/..", "a/\x00b"} {
		if _, err := Clean(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q) err = %v; want ErrInvalidPath", bad, err)
		}
	}
}

func TestSymlinkEscape(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.outside, "secret.txt"), []byte("secret"), 0o644)
	e.write(t, "dir/inside.txt", "ok")
	must(t, os.Symlink(filepath.Join(e.outside, "secret.txt"), filepath.Join(e.data, "abs-link")))
	must(t, os.Symlink("../outside", filepath.Join(e.data, "rel-dir-link")))
	must(t, os.Symlink("dir/inside.txt", filepath.Join(e.data, "good-link")))

	for _, p := range []string{"abs-link", "rel-dir-link", "rel-dir-link/secret.txt"} {
		if _, _, err := e.fs.Stat(p); err == nil {
			t.Errorf("Stat(%q) succeeded; want refusal", p)
		}
		if f, err := e.fs.Root.Open(p); err == nil {
			f.Close()
			t.Errorf("Open(%q) succeeded; want refusal", p)
		}
	}
	if _, _, err := e.fs.Stat("rel-dir-link/secret.txt"); !errors.Is(err, ErrEscape) {
		t.Errorf("escape error = %v; want ErrEscape", err)
	}
	if _, err := e.fs.List("rel-dir-link"); err == nil {
		t.Error("List through escaping dir link succeeded")
	}
	// Links inside the root work; escaping links are hidden from listings.
	es, err := e.fs.List(".")
	must(t, err)
	names := map[string]bool{}
	for _, x := range es {
		names[x.Name] = true
	}
	if !names["good-link"] || !names["dir"] || names["abs-link"] || names["rel-dir-link"] {
		t.Errorf("listing = %v", names)
	}
	// Search must not wander outside either.
	var found []string
	must(t, e.fs.Search(context.Background(), ".", []string{"secret"}, func(x Entry) bool { found = append(found, x.Path); return true }))
	if len(found) != 0 {
		t.Errorf("search found %v outside the root", found)
	}
	// Moving or deleting through an escaping link is refused.
	if _, err := e.fs.Move("rel-dir-link/secret.txt", "stolen.txt", false); err == nil {
		t.Error("move out through a symlink succeeded")
	}
	if _, err := e.fs.Mkdir("rel-dir-link/new", false); err == nil {
		t.Error("mkdir through a symlink succeeded")
	}
	if _, err := os.Stat(filepath.Join(e.outside, "new")); err == nil {
		t.Error("directory was created outside the root")
	}
}

func TestMove(t *testing.T) {
	e := newEnv(t)
	e.write(t, "a/x.txt", "x")
	e.write(t, "b/y.txt", "y")
	if _, err := e.fs.Move("a", "a/sub/a", false); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("move into itself: %v", err)
	}
	if _, err := e.fs.Move("a/x.txt", "b/y.txt", false); !errors.Is(err, fs.ErrExist) {
		t.Errorf("move onto existing: %v", err)
	}
	if _, err := e.fs.Move("a/x.txt", "b/y.txt", true); err != nil {
		t.Errorf("overwrite: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.data, "b/y.txt")); string(b) != "x" {
		t.Errorf("content after overwrite = %q", b)
	}
	if _, err := e.fs.Move("b", "c", false); err != nil {
		t.Errorf("rename dir: %v", err)
	}
}

func TestTrash(t *testing.T) {
	e := newEnv(t)
	e.write(t, "docs/a.txt", "hello")
	it, err := e.fs.Delete("docs/a.txt")
	must(t, err)
	if _, err := os.Stat(filepath.Join(e.data, "docs/a.txt")); !os.IsNotExist(err) {
		t.Fatal("file still in data root")
	}
	items, err := e.fs.ListTrash()
	must(t, err)
	if len(items) != 1 || items[0].Path != "/docs/a.txt" {
		t.Fatalf("trash = %+v", items)
	}
	// Restore recreates missing parents.
	os.RemoveAll(filepath.Join(e.data, "docs"))
	if _, err := e.fs.Restore(it.ID, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.data, "docs/a.txt")); string(b) != "hello" {
		t.Fatalf("restored content %q", b)
	}
	// Restore conflict.
	it, _ = e.fs.Delete("docs/a.txt")
	e.write(t, "docs/a.txt", "new")
	if _, err := e.fs.Restore(it.ID, ""); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("restore over existing: %v", err)
	}
	// Purge after TTL.
	must(t, e.fs.PurgeOldTrash(time.Now()))
	if items, _ := e.fs.ListTrash(); len(items) != 1 {
		t.Fatal("purged too early")
	}
	must(t, e.fs.PurgeOldTrash(time.Now().Add(31*24*time.Hour)))
	if items, _ := e.fs.ListTrash(); len(items) != 0 {
		t.Fatal("not purged after 30 days")
	}
	if _, err := e.fs.Delete("."); !errors.Is(err, ErrInvalidPath) {
		t.Fatal("deleting the root must be refused")
	}
	if err := e.fs.PurgeTrash("../data"); err == nil {
		t.Fatal("bad trash id accepted")
	}
}

func TestChunkedUploadAndResume(t *testing.T) {
	e := newEnv(t)
	u := NewUploads(e.fs)
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB
	up, err := u.Create(1, "big.bin", int64(len(data)), false, nil)
	must(t, err)
	if _, err := u.Get(2, up.ID); err == nil {
		t.Fatal("another user can see the upload")
	}
	chunk := int64(300_000)
	// First chunk.
	up, err = u.WriteChunk(1, up.ID, 0, chunk, bytes.NewReader(data[:chunk]), "")
	must(t, err)
	if up.Offset != chunk {
		t.Fatalf("offset = %d", up.Offset)
	}
	// Interrupted second chunk: body ends early. Offset must not move.
	_, err = u.WriteChunk(1, up.ID, chunk, chunk, bytes.NewReader(data[chunk:chunk+1000]), "")
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("short body err = %v", err)
	}
	up, _ = u.Get(1, up.ID)
	if up.Offset != chunk {
		t.Fatalf("offset after interruption = %d; want %d", up.Offset, chunk)
	}
	// Wrong offset is rejected and reports the current one.
	if up2, err := u.WriteChunk(1, up.ID, 0, chunk, bytes.NewReader(data[:chunk]), ""); !errors.Is(err, ErrOffsetMismatch) || up2.Offset != chunk {
		t.Fatalf("offset mismatch err = %v", err)
	}
	// Bad checksum is rejected.
	if _, err := u.WriteChunk(1, up.ID, chunk, chunk, bytes.NewReader(data[chunk:2*chunk]), strings.Repeat("0", 64)); !errors.Is(err, ErrChecksum) {
		t.Fatalf("checksum err = %v", err)
	}
	// Resume with a fresh Uploads (as after a server restart).
	u = NewUploads(e.fs)
	for off := up.Offset; off < int64(len(data)); {
		end := min(off+chunk, int64(len(data)))
		sum := sha256.Sum256(data[off:end])
		up, err = u.WriteChunk(1, up.ID, off, end-off, bytes.NewReader(data[off:end]), hex.EncodeToString(sum[:]))
		must(t, err)
		off = up.Offset
	}
	if !up.Done || up.Entry == nil || up.Entry.Size != int64(len(data)) {
		t.Fatalf("upload not done: %+v", up)
	}
	got, err := os.ReadFile(filepath.Join(e.data, "big.bin"))
	must(t, err)
	if !bytes.Equal(got, data) {
		t.Fatal("content mismatch")
	}
	if _, err := os.Stat(filepath.Join(e.base, "uploads", up.ID+".part")); !os.IsNotExist(err) {
		t.Fatal("part file left behind")
	}
	// Existing target without overwrite.
	if _, err := u.Create(1, "big.bin", 10, false, nil); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("create over existing: %v", err)
	}
	// Missing parent.
	if _, err := u.Create(1, "nope/x.bin", 10, false, nil); !errors.Is(err, ErrParentMissing) {
		t.Fatalf("missing parent: %v", err)
	}
	// Zero-byte file completes immediately.
	up, err = u.Create(1, "empty.txt", 0, false, nil)
	must(t, err)
	if !up.Done {
		t.Fatal("empty upload not done")
	}
}

func TestUploadMTimeAndOverwrite(t *testing.T) {
	e := newEnv(t)
	e.write(t, "f.txt", "old")
	u := NewUploads(e.fs)
	mt := time.Date(2020, 5, 1, 12, 0, 0, 0, time.UTC)
	up, err := u.Create(1, "f.txt", 3, true, &mt)
	must(t, err)
	up, err = u.WriteChunk(1, up.ID, 0, 3, strings.NewReader("new"), "")
	must(t, err)
	st, _ := os.Stat(filepath.Join(e.data, "f.txt"))
	if !st.ModTime().Equal(mt) {
		t.Errorf("mtime = %v", st.ModTime())
	}
	if b, _ := os.ReadFile(filepath.Join(e.data, "f.txt")); string(b) != "new" {
		t.Errorf("content = %q", b)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
