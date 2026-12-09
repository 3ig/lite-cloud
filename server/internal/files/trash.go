package files

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// ErrTrashCrossDevice means trash_dir is on another filesystem than the data
// root, so a delete would need a full copy. It is refused instead.
var ErrTrashCrossDevice = errors.New("trash_dir must be on the same filesystem as data_root")

// TrashItem is one deleted file or directory.
type TrashItem struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"` // original location
	Type      string    `json:"type"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

var trashIDRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[0-9a-f]{8}$`)

func newTrashID(now time.Time) string {
	b := make([]byte, 4)
	rand.Read(b)
	return now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b)
}

// SameDeviceWarnings returns warnings about directories that are on another
// filesystem than the data root.
func (f *FS) SameDeviceWarnings() []string {
	var w []string
	if !sameDevice(f.RootPath, f.TrashDir) {
		w = append(w, "trash_dir is on another filesystem than data_root: deletes will be refused")
	}
	if !sameDevice(f.RootPath, f.UploadDir) {
		w = append(w, "upload_dir is on another filesystem than data_root: finished uploads will be copied instead of renamed")
	}
	return w
}

// Delete moves rel into the trash.
func (f *FS) Delete(rel string) (TrashItem, error) {
	if rel == "." {
		return TrashItem{}, ErrInvalidPath
	}
	fi, err := f.Root.Lstat(rel)
	if err != nil {
		return TrashItem{}, MapErr(err)
	}
	parent, err := f.Root.Open(path.Dir(rel))
	if err != nil {
		return TrashItem{}, MapErr(err)
	}
	defer parent.Close()

	now := time.Now().UTC()
	it := TrashItem{ID: newTrashID(now), Name: fi.Name(), Path: APIPath(rel), Type: "file", Size: fi.Size(),
		DeletedAt: now.Truncate(time.Second), ExpiresAt: now.Add(f.TrashTTL).Truncate(time.Second)}
	if fi.IsDir() {
		it.Type, it.Size = "dir", 0
	}
	dir := filepath.Join(f.TrashDir, it.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return TrashItem{}, err
	}
	meta, _ := json.Marshal(it)
	if err := os.WriteFile(filepath.Join(dir, "info.json"), meta, 0o600); err != nil {
		os.RemoveAll(dir)
		return TrashItem{}, err
	}
	td, err := os.Open(dir)
	if err != nil {
		os.RemoveAll(dir)
		return TrashItem{}, err
	}
	defer td.Close()
	if err := renameAt(parent, path.Base(rel), td, "item"); err != nil {
		os.RemoveAll(dir)
		if isCrossDevice(err) {
			return TrashItem{}, ErrTrashCrossDevice
		}
		return TrashItem{}, err
	}
	return it, nil
}

func (f *FS) trashInfo(id string) (TrashItem, error) {
	if !trashIDRe.MatchString(id) {
		return TrashItem{}, fs.ErrNotExist
	}
	b, err := os.ReadFile(filepath.Join(f.TrashDir, id, "info.json"))
	if err != nil {
		return TrashItem{}, err
	}
	var it TrashItem
	if err := json.Unmarshal(b, &it); err != nil {
		return TrashItem{}, err
	}
	if _, err := os.Lstat(filepath.Join(f.TrashDir, id, "item")); err != nil {
		return TrashItem{}, err
	}
	return it, nil
}

// ListTrash returns trash items, newest first.
func (f *FS) ListTrash() ([]TrashItem, error) {
	des, err := os.ReadDir(f.TrashDir)
	if err != nil {
		return nil, err
	}
	out := []TrashItem{}
	for _, de := range des {
		if it, err := f.trashInfo(de.Name()); err == nil {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeletedAt.After(out[j].DeletedAt) })
	return out, nil
}

// Restore moves a trash item back. If to is "" it goes to its original path.
// Missing parent directories are recreated.
func (f *FS) Restore(id, to string) (Entry, error) {
	it, err := f.trashInfo(id)
	if err != nil {
		return Entry{}, err
	}
	if to == "" {
		if to, err = Clean(it.Path); err != nil {
			return Entry{}, err
		}
	}
	if to == "." || !ValidName(path.Base(to)) {
		return Entry{}, ErrInvalidPath
	}
	if _, err := f.Root.Lstat(to); err == nil {
		return Entry{}, fs.ErrExist
	}
	if err := f.Root.MkdirAll(path.Dir(to), 0o755); err != nil {
		return Entry{}, MapErr(err)
	}
	parent, err := f.Root.Open(path.Dir(to))
	if err != nil {
		return Entry{}, MapErr(err)
	}
	defer parent.Close()
	dir := filepath.Join(f.TrashDir, id)
	td, err := os.Open(dir)
	if err != nil {
		return Entry{}, err
	}
	defer td.Close()
	if err := renameAt(td, "item", parent, path.Base(to)); err != nil {
		return Entry{}, err
	}
	os.RemoveAll(dir)
	e, _, err := f.Stat(to)
	return e, err
}

// PurgeTrash permanently deletes one item.
func (f *FS) PurgeTrash(id string) error {
	if !trashIDRe.MatchString(id) {
		return fs.ErrNotExist
	}
	dir := filepath.Join(f.TrashDir, id)
	if _, err := os.Lstat(dir); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// EmptyTrash permanently deletes everything in the trash.
func (f *FS) EmptyTrash() error { return f.purge(func(string, time.Time) bool { return true }) }

// PurgeOldTrash deletes items older than the trash TTL. Directories that are
// left over from an interrupted delete (no info.json) are removed after a day.
func (f *FS) PurgeOldTrash(now time.Time) error {
	return f.purge(func(id string, deleted time.Time) bool { return now.Sub(deleted) > f.TrashTTL })
}

func (f *FS) purge(match func(id string, deleted time.Time) bool) error {
	des, err := os.ReadDir(f.TrashDir)
	if err != nil {
		return err
	}
	var errs []error
	for _, de := range des {
		id := de.Name()
		if !trashIDRe.MatchString(id) {
			continue
		}
		it, err := f.trashInfo(id)
		deleted := it.DeletedAt
		if err != nil {
			// Broken entry: date it by the id, keep it a day for safety.
			t, perr := time.Parse("20060102T150405", id[:15])
			if perr != nil || time.Since(t) < 24*time.Hour {
				continue
			}
			deleted = time.Time{}
		}
		if err != nil || match(id, deleted) {
			if err := os.RemoveAll(filepath.Join(f.TrashDir, id)); err != nil {
				errs = append(errs, fmt.Errorf("purge %s: %w", id, err))
			}
		}
	}
	return errors.Join(errs...)
}
