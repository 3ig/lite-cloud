// Package files is the filesystem layer. Every access to the data root goes
// through an os.Root, so "../" and symlinks pointing outside the root cannot
// escape it. There is no index: the filesystem is the only source of truth.
package files

import (
	"context"
	"errors"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var (
	// ErrInvalidPath is returned for paths with ".." components, NUL bytes,
	// or operations on the root that make no sense (deleting "/").
	ErrInvalidPath = errors.New("invalid path")
	// ErrEscape is returned when a symlink would leave the data root.
	ErrEscape = errors.New("path escapes the data root")
	// ErrNotDir / ErrIsDir describe type mismatches.
	ErrNotDir = errors.New("not a directory")
	ErrIsDir  = errors.New("is a directory")
)

// FS is the data root plus the trash and upload directories that live
// outside it.
type FS struct {
	Root      *os.Root
	RootPath  string
	TrashDir  string
	UploadDir string
	TrashTTL  time.Duration
}

// New opens the data root.
func New(dataRoot, trashDir, uploadDir string, trashTTL time.Duration) (*FS, error) {
	r, err := os.OpenRoot(dataRoot)
	if err != nil {
		return nil, err
	}
	return &FS{Root: r, RootPath: dataRoot, TrashDir: trashDir, UploadDir: uploadDir, TrashTTL: trashTTL}, nil
}

func (f *FS) Close() error { return f.Root.Close() }

// Clean converts an API path ("/a/b", "a/b", "/", "") into a path relative
// to the root ("a/b" or "."). It rejects ".." components and NUL bytes
// instead of silently clamping them.
func Clean(p string) (string, error) {
	if strings.IndexByte(p, 0) >= 0 {
		return "", ErrInvalidPath
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", ErrInvalidPath
		}
	}
	c := path.Clean("/" + p)
	if c == "/" {
		return ".", nil
	}
	return c[1:], nil
}

// APIPath converts a root-relative path back to the "/a/b" form.
func APIPath(rel string) string {
	if rel == "." || rel == "" {
		return "/"
	}
	return "/" + rel
}

// MapErr turns os.Root errors into package errors where possible.
func MapErr(err error) error {
	if err == nil {
		return nil
	}
	var pe *fs.PathError
	if errors.As(err, &pe) && strings.Contains(pe.Err.Error(), "escapes") {
		return ErrEscape
	}
	if strings.Contains(err.Error(), "path escapes") {
		return ErrEscape
	}
	return err
}

// Entry describes one file or directory.
type Entry struct {
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Type  string    `json:"type"` // "dir" or "file"
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
	Mime  string    `json:"mime,omitempty"`
}

// NewEntry builds an Entry from a stat result.
func NewEntry(rel string, fi fs.FileInfo) Entry {
	e := Entry{Name: fi.Name(), Path: APIPath(rel), Size: fi.Size(), MTime: fi.ModTime().UTC().Truncate(time.Millisecond)}
	if rel == "." {
		e.Name = ""
	}
	if fi.IsDir() {
		e.Type = "dir"
		e.Size = 0
	} else {
		e.Type = "file"
		e.Mime = MimeType(fi.Name())
	}
	return e
}

// Stat follows symlinks (inside the root only).
func (f *FS) Stat(rel string) (Entry, fs.FileInfo, error) {
	fi, err := f.Root.Stat(rel)
	if err != nil {
		return Entry{}, nil, MapErr(err)
	}
	return NewEntry(rel, fi), fi, nil
}

// List returns the entries of a directory, directories first, then by name.
// Symlinks are resolved inside the root; links that escape it or are broken
// are left out.
func (f *FS) List(rel string) ([]Entry, error) {
	return ListRoot(f.Root, rel)
}

// ListRoot lists a directory of any os.Root (also used for share links).
func ListRoot(r *os.Root, rel string) ([]Entry, error) {
	d, err := r.Open(rel)
	if err != nil {
		return nil, MapErr(err)
	}
	defer d.Close()
	st, err := d.Stat()
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, ErrNotDir
	}
	des, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		child := path.Join(rel, de.Name())
		var fi fs.FileInfo
		if de.Type()&fs.ModeSymlink != 0 {
			fi, err = r.Stat(child)
		} else {
			fi, err = de.Info()
		}
		if err != nil {
			continue
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			continue // sockets, devices, fifos
		}
		e := NewEntry(child, fi)
		e.Name = de.Name()
		out = append(out, e)
	}
	SortEntries(out)
	return out, nil
}

// SortEntries sorts directories first, then case-insensitively by name.
func SortEntries(es []Entry) {
	sort.Slice(es, func(i, j int) bool {
		if (es[i].Type == "dir") != (es[j].Type == "dir") {
			return es[i].Type == "dir"
		}
		a, b := strings.ToLower(es[i].Name), strings.ToLower(es[j].Name)
		if a != b {
			return a < b
		}
		return es[i].Name < es[j].Name
	})
}

// ValidName checks a single path element (for mkdir/rename targets).
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00") && len(name) <= 255
}

// Mkdir creates a directory. With parents, missing parents are created too.
func (f *FS) Mkdir(rel string, parents bool) (Entry, error) {
	if rel == "." || !ValidName(path.Base(rel)) {
		return Entry{}, ErrInvalidPath
	}
	var err error
	if parents {
		err = f.Root.MkdirAll(rel, 0o755)
	} else {
		err = f.Root.Mkdir(rel, 0o755)
	}
	if err != nil {
		return Entry{}, MapErr(err)
	}
	e, _, err := f.Stat(rel)
	return e, err
}

// Move renames from to to. When overwrite is set an existing *file* at the
// destination is replaced; an existing directory is never replaced.
func (f *FS) Move(from, to string, overwrite bool) (Entry, error) {
	if from == "." || to == "." || !ValidName(path.Base(to)) {
		return Entry{}, ErrInvalidPath
	}
	if from == to {
		return Entry{}, ErrInvalidPath
	}
	if strings.HasPrefix(to, from+"/") {
		return Entry{}, ErrInvalidPath // into itself
	}
	src, err := f.Root.Lstat(from)
	if err != nil {
		return Entry{}, MapErr(err)
	}
	if dst, err := f.Root.Lstat(to); err == nil {
		// Allow a case-only rename on case-insensitive filesystems.
		if !os.SameFile(src, dst) {
			if !overwrite || dst.IsDir() || src.IsDir() {
				return Entry{}, fs.ErrExist
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Entry{}, MapErr(err)
	}
	if err := f.Root.Rename(from, to); err != nil {
		return Entry{}, MapErr(err)
	}
	e, _, err := f.Stat(to)
	return e, err
}

// Walk calls fn for every entry below rel whose name matches all terms
// (case-insensitive substrings). It stops when fn returns false or ctx ends.
func (f *FS) Search(ctx context.Context, rel string, terms []string, fn func(Entry) bool) error {
	for i := range terms {
		terms[i] = strings.ToLower(terms[i])
	}
	fsys := f.Root.FS()
	return fs.WalkDir(fsys, rel, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() && p != rel {
				return fs.SkipDir
			}
			if p == rel {
				return MapErr(err)
			}
			return nil
		}
		if p == rel {
			return nil
		}
		name := strings.ToLower(d.Name())
		for _, t := range terms {
			if !strings.Contains(name, t) {
				return nil
			}
		}
		var fi fs.FileInfo
		if d.Type()&fs.ModeSymlink != 0 {
			fi, err = f.Root.Stat(p)
		} else {
			fi, err = d.Info()
		}
		if err != nil || (!fi.IsDir() && !fi.Mode().IsRegular()) {
			return nil
		}
		e := NewEntry(p, fi)
		e.Name = d.Name()
		if !fn(e) {
			return fs.SkipAll
		}
		return nil
	})
}

var extraMime = map[string]string{
	".mkv": "video/x-matroska", ".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime",
	".webm": "video/webm", ".avi": "video/x-msvideo", ".3gp": "video/3gpp", ".ts": "video/mp2t",
	".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".wmv": "video/x-ms-wmv", ".flv": "video/x-flv",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac",
	".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".wma": "audio/x-ms-wma",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp", ".tif": "image/tiff", ".tiff": "image/tiff",
	".heic": "image/heic", ".heif": "image/heif", ".avif": "image/avif", ".svg": "image/svg+xml",
	".pdf": "application/pdf", ".txt": "text/plain; charset=utf-8", ".md": "text/markdown; charset=utf-8",
	".log": "text/plain; charset=utf-8", ".csv": "text/csv; charset=utf-8", ".json": "application/json",
	".xml": "application/xml", ".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".zip": "application/zip", ".7z": "application/x-7z-compressed", ".rar": "application/vnd.rar",
	".gz": "application/gzip", ".tar": "application/x-tar", ".apk": "application/vnd.android.package-archive",
	".epub": "application/epub+zip", ".srt": "application/x-subrip", ".vtt": "text/vtt",
	".doc": "application/msword", ".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls": "application/vnd.ms-excel", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt": "application/vnd.ms-powerpoint", ".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt": "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet",
}

// MimeType guesses a MIME type from the file name.
func MimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := extraMime[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}
