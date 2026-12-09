package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/thumbs"
)

// fileCSP is sent with every served file. "sandbox" keeps an HTML or SVG
// file opened inline from running scripts on our origin. PDFs are exempt,
// because browsers refuse to run their PDF viewer in a sandbox.
const fileCSP = "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'"

func contentDisposition(kind, name string) string {
	return mime.FormatMediaType(kind, map[string]string{"filename": name})
}

// serveFile serves one file with http.ServeContent, so Range, If-Range,
// If-Modified-Since and HEAD all work (video/music seeking).
func serveFile(w http.ResponseWriter, r *http.Request, root *os.Root, rel string, inline bool) error {
	f, err := root.Open(rel)
	if err != nil {
		return files.MapErr(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.IsDir() {
		return files.ErrIsDir
	}
	if !st.Mode().IsRegular() {
		return fs.ErrNotExist
	}
	name := st.Name()
	if rel != "." {
		name = path.Base(rel)
	}
	ct := files.MimeType(name)
	h := w.Header()
	h.Set("Content-Type", ct)
	if inline {
		h.Set("Content-Disposition", contentDisposition("inline", name))
	} else {
		h.Set("Content-Disposition", contentDisposition("attachment", name))
	}
	if ct != "application/pdf" {
		h.Set("Content-Security-Policy", fileCSP)
	}
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", fmt.Sprintf(`"%x-%x"`, st.Size(), st.ModTime().UnixNano()))
	http.ServeContent(w, r, name, st.ModTime(), f)
	return nil
}

func (s *Server) serveThumb(w http.ResponseWriter, r *http.Request, root *os.Root, rel string) {
	fi, err := root.Stat(rel)
	if err != nil {
		s.fail(w, r, files.MapErr(err))
		return
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	f, err := s.thumbs.Get(r.Context(), root, rel, fi, size)
	if err != nil {
		if errors.Is(err, thumbs.ErrUnsupported) {
			writeError(w, http.StatusNotFound, "no_thumbnail", "no thumbnail for this file")
			return
		}
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("ETag", fmt.Sprintf(`"t%x-%x-%d"`, fi.Size(), fi.ModTime().UnixNano(), thumbs.RoundSize(size)))
	http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
}

// compressed lists extensions stored without compression in zip files.
var compressed = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".heif": true, ".avif": true,
	".mp4": true, ".m4v": true, ".mkv": true, ".mov": true, ".webm": true, ".avi": true, ".3gp": true,
	".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true,
	".zip": true, ".gz": true, ".7z": true, ".rar": true, ".xz": true, ".bz2": true, ".zst": true, ".apk": true,
	".docx": true, ".xlsx": true, ".pptx": true, ".odt": true, ".ods": true, ".epub": true, ".pdf": true,
}

// serveZip streams a zip of a directory. name overrides the archive name.
func (s *Server) serveZip(w http.ResponseWriter, r *http.Request, root *os.Root, rel, name string) error {
	st, err := root.Stat(rel)
	if err != nil {
		return files.MapErr(err)
	}
	if !st.IsDir() {
		return files.ErrNotDir
	}
	if name == "" {
		name = path.Base(rel)
		if rel == "." {
			name = "files"
		}
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", contentDisposition("attachment", name+".zip"))
	h.Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	fsys := root.FS()
	walkErr := fs.WalkDir(fsys, rel, func(p string, d fs.DirEntry, err error) error {
		if err := r.Context().Err(); err != nil {
			return err
		}
		if err != nil {
			if d != nil && d.IsDir() && p != rel {
				return fs.SkipDir
			}
			return nil
		}
		inZip := strings.TrimPrefix(strings.TrimPrefix(p, rel), "/")
		if rel == "." {
			inZip = p
		}
		if p == rel {
			return nil
		}
		fi, err := root.Stat(p) // follows symlinks inside the root only
		if err != nil {
			return nil
		}
		if fi.IsDir() {
			if d.Type()&fs.ModeSymlink != 0 {
				return nil // don't follow directory symlinks (loops)
			}
			_, err := zw.CreateHeader(&zip.FileHeader{Name: name + "/" + inZip + "/", Modified: fi.ModTime(), Method: zip.Store})
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		f, err := root.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		hdr, _ := zip.FileInfoHeader(fi)
		hdr.Name = name + "/" + inZip
		hdr.Method = zip.Deflate
		if compressed[strings.ToLower(filepath.Ext(p))] {
			hdr.Method = zip.Store
		}
		zf, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = io.Copy(zf, f)
		return err
	})
	if walkErr != nil {
		// Headers are gone; abort the connection so the client sees a
		// broken download instead of a truncated "valid" zip.
		panic(http.ErrAbortHandler)
	}
	return zw.Close()
}
