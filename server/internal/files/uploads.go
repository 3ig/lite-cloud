package files

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// ChunkSize is the recommended chunk size returned to clients.
	ChunkSize = 32 << 20
	// MaxChunkSize is the largest chunk the server accepts in one request.
	MaxChunkSize = 64 << 20
	// UploadTTL is how long an unfinished upload is kept after its last chunk.
	UploadTTL = 7 * 24 * time.Hour
	// DoneTTL is how long a finished upload's status stays queryable.
	DoneTTL = 24 * time.Hour
)

var (
	ErrOffsetMismatch = errors.New("offset does not match the upload's current offset")
	ErrUploadBusy     = errors.New("another request is writing to this upload")
	ErrUploadDone     = errors.New("upload already completed")
	ErrIncomplete     = errors.New("chunk body ended early")
	ErrChecksum       = errors.New("chunk checksum mismatch")
	ErrTooLarge       = errors.New("chunk exceeds the declared upload size or the maximum chunk size")
	ErrNoSpace        = errors.New("not enough free space")
	ErrParentMissing  = errors.New("parent directory does not exist")
)

// Upload is the state of one chunked upload. It is stored as <id>.json next
// to the data file <id>.part in the upload dir (outside the data root).
type Upload struct {
	ID        string     `json:"id"`
	User      int64      `json:"-"`
	Path      string     `json:"path"`
	Size      int64      `json:"size"`
	Offset    int64      `json:"offset"`
	ChunkSize int64      `json:"chunk_size"`
	Overwrite bool       `json:"overwrite"`
	MTime     *time.Time `json:"mtime,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Done      bool       `json:"done"`
	Entry     *Entry     `json:"entry,omitempty"`
}

type uploadFile struct {
	Upload
	UserID int64 `json:"user_id"`
}

// Uploads manages chunked uploads.
type Uploads struct {
	fs    *FS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func NewUploads(f *FS) *Uploads { return &Uploads{fs: f, locks: map[string]*sync.Mutex{}} }

var uploadIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (u *Uploads) lock(id string) (*sync.Mutex, bool) {
	u.mu.Lock()
	m, ok := u.locks[id]
	if !ok {
		m = &sync.Mutex{}
		u.locks[id] = m
	}
	u.mu.Unlock()
	return m, m.TryLock()
}

func (u *Uploads) file(id, ext string) string { return filepath.Join(u.fs.UploadDir, id+ext) }

func (u *Uploads) load(id string, user int64) (*Upload, error) {
	if !uploadIDRe.MatchString(id) {
		return nil, fs.ErrNotExist
	}
	b, err := os.ReadFile(u.file(id, ".json"))
	if err != nil {
		return nil, err
	}
	var uf uploadFile
	if err := json.Unmarshal(b, &uf); err != nil {
		return nil, err
	}
	if uf.UserID != user {
		return nil, fs.ErrNotExist
	}
	uf.Upload.User = uf.UserID
	return &uf.Upload, nil
}

func (u *Uploads) save(up *Upload) error {
	b, _ := json.Marshal(uploadFile{Upload: *up, UserID: up.User})
	tmp := u.file(up.ID, ".json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, u.file(up.ID, ".json"))
}

// Create starts an upload of size bytes to rel.
func (u *Uploads) Create(user int64, rel string, size int64, overwrite bool, mtime *time.Time) (*Upload, error) {
	if rel == "." || !ValidName(path.Base(rel)) || size < 0 {
		return nil, ErrInvalidPath
	}
	if st, err := u.fs.Root.Stat(path.Dir(rel)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrParentMissing
		}
		return nil, MapErr(err)
	} else if !st.IsDir() {
		return nil, ErrNotDir
	}
	if fi, err := u.fs.Root.Lstat(rel); err == nil {
		if fi.IsDir() || !overwrite {
			return nil, fs.ErrExist
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, MapErr(err)
	}
	if free, err := freeSpace(u.fs.UploadDir); err == nil && uint64(size) > free {
		return nil, ErrNoSpace
	}
	b := make([]byte, 16)
	rand.Read(b)
	now := time.Now().UTC().Truncate(time.Second)
	up := &Upload{ID: hex.EncodeToString(b), User: user, Path: APIPath(rel), Size: size, ChunkSize: ChunkSize,
		Overwrite: overwrite, MTime: mtime, CreatedAt: now, UpdatedAt: now}
	f, err := os.OpenFile(u.file(up.ID, ".part"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	f.Close()
	if err := u.save(up); err != nil {
		os.Remove(u.file(up.ID, ".part"))
		return nil, err
	}
	if size == 0 {
		m, _ := u.lock(up.ID)
		defer m.Unlock()
		if err := u.finish(up); err != nil {
			return up, err
		}
	}
	return up, nil
}

// Get returns the upload's state.
func (u *Uploads) Get(user int64, id string) (*Upload, error) { return u.load(id, user) }

// List returns the user's unfinished uploads.
func (u *Uploads) List(user int64) ([]*Upload, error) {
	des, err := os.ReadDir(u.fs.UploadDir)
	if err != nil {
		return nil, err
	}
	out := []*Upload{}
	for _, de := range des {
		id, ok := strings.CutSuffix(de.Name(), ".json")
		if !ok {
			continue
		}
		if up, err := u.load(id, user); err == nil && !up.Done {
			out = append(out, up)
		}
	}
	return out, nil
}

// Cancel aborts an upload and deletes its data.
func (u *Uploads) Cancel(user int64, id string) error {
	if _, err := u.load(id, user); err != nil {
		return err
	}
	m, ok := u.lock(id)
	if !ok {
		return ErrUploadBusy
	}
	defer m.Unlock()
	os.Remove(u.file(id, ".part"))
	return os.Remove(u.file(id, ".json"))
}

// WriteChunk appends length bytes from body at offset. The offset must equal
// the upload's current offset. If the body ends early or the optional
// sha256 (hex) does not match, the partial chunk is discarded and the offset
// stays where it was, so the client can simply resend the chunk. When the
// last byte arrives the file is moved into place.
func (u *Uploads) WriteChunk(user int64, id string, offset, length int64, body io.Reader, sha256hex string) (*Upload, error) {
	if _, err := u.load(id, user); err != nil {
		return nil, err
	}
	m, ok := u.lock(id)
	if !ok {
		return nil, ErrUploadBusy
	}
	defer m.Unlock()
	up, err := u.load(id, user) // reload under the lock
	if err != nil {
		return nil, err
	}
	if up.Done {
		return up, ErrUploadDone
	}
	if offset != up.Offset {
		return up, ErrOffsetMismatch
	}
	if length < 0 || length > MaxChunkSize || offset+length > up.Size {
		return up, ErrTooLarge
	}
	f, err := os.OpenFile(u.file(id, ".part"), os.O_WRONLY, 0)
	if err != nil {
		return up, err
	}
	defer f.Close()
	// Drop anything past the committed offset (left by a crash).
	if err := f.Truncate(offset); err != nil {
		return up, err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return up, err
	}
	var h hash.Hash
	src := io.LimitReader(body, length)
	if sha256hex != "" {
		h = sha256.New()
		src = io.TeeReader(src, h)
	}
	n, cerr := io.Copy(f, src)
	fail := func(e error) (*Upload, error) {
		f.Truncate(offset)
		return up, e
	}
	if cerr != nil {
		return fail(fmt.Errorf("%w: %v", ErrIncomplete, cerr))
	}
	if n != length {
		return fail(ErrIncomplete)
	}
	if h != nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha256hex) {
		return fail(ErrChecksum)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	up.Offset = offset + n
	up.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	if err := u.save(up); err != nil {
		return fail(err)
	}
	if up.Offset == up.Size {
		f.Close()
		if err := u.finish(up); err != nil {
			return up, err
		}
	}
	return up, nil
}

// finish moves the completed .part file to its destination (caller holds
// the upload's lock). On failure the upload stays complete-but-not-done and
// finishing can be retried with Complete.
func (u *Uploads) finish(up *Upload) error {
	rel, err := Clean(up.Path)
	if err != nil {
		return err
	}
	if fi, err := u.fs.Root.Lstat(rel); err == nil {
		if fi.IsDir() || !up.Overwrite {
			return fs.ErrExist
		}
	}
	part := u.file(up.ID, ".part")
	if up.MTime != nil {
		os.Chtimes(part, *up.MTime, *up.MTime)
	}
	parent, err := u.fs.Root.Open(path.Dir(rel))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrParentMissing
		}
		return MapErr(err)
	}
	defer parent.Close()
	ud, err := os.Open(u.fs.UploadDir)
	if err != nil {
		return err
	}
	defer ud.Close()
	err = renameAt(ud, up.ID+".part", parent, path.Base(rel))
	if err != nil && isCrossDevice(err) {
		err = u.copyInto(part, rel, up)
	}
	if err != nil {
		return err
	}
	e, _, err := u.fs.Stat(rel)
	if err != nil {
		return err
	}
	up.Done = true
	up.Entry = &e
	up.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	return u.save(up)
}

// copyInto is the cross-filesystem fallback: copy to a hidden temp name in
// the destination directory, then rename atomically inside the root.
func (u *Uploads) copyInto(part, rel string, up *Upload) error {
	src, err := os.Open(part)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp := path.Join(path.Dir(rel), ".lc-upload-"+up.ID)
	dst, err := u.fs.Root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return MapErr(err)
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil && up.MTime != nil {
		err = u.fs.Root.Chtimes(tmp, *up.MTime, *up.MTime)
	}
	if err == nil {
		err = u.fs.Root.Rename(tmp, rel)
	}
	if err != nil {
		u.fs.Root.Remove(tmp)
		return err
	}
	return os.Remove(part)
}

// Complete retries moving a fully uploaded file into place (for example
// after the destination conflict was resolved).
func (u *Uploads) Complete(user int64, id string, overwrite bool) (*Upload, error) {
	m, ok := u.lock(id)
	if !ok {
		return nil, ErrUploadBusy
	}
	defer m.Unlock()
	up, err := u.load(id, user)
	if err != nil {
		return nil, err
	}
	if up.Done {
		return up, nil
	}
	if up.Offset != up.Size {
		return up, ErrOffsetMismatch
	}
	if overwrite {
		up.Overwrite = true
	}
	return up, u.finish(up)
}

// Cleanup deletes unfinished uploads idle for UploadTTL and finished upload
// records older than DoneTTL.
func (u *Uploads) Cleanup(now time.Time) {
	des, err := os.ReadDir(u.fs.UploadDir)
	if err != nil {
		return
	}
	for _, de := range des {
		id, ok := strings.CutSuffix(de.Name(), ".json")
		if !ok || !uploadIDRe.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(u.file(id, ".json"))
		if err != nil {
			continue
		}
		var uf uploadFile
		if json.Unmarshal(b, &uf) != nil {
			continue
		}
		ttl := UploadTTL
		if uf.Done {
			ttl = DoneTTL
		}
		if now.Sub(uf.UpdatedAt) > ttl {
			if m, ok := u.lock(id); ok {
				os.Remove(u.file(id, ".part"))
				os.Remove(u.file(id, ".json"))
				m.Unlock()
				u.mu.Lock()
				delete(u.locks, id)
				u.mu.Unlock()
			}
		}
	}
}
