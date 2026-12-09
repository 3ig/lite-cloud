package server

import (
	"context"
	"errors"
	"net/http"
	"os"

	"golang.org/x/net/webdav"

	"github.com/3ig/lite-cloud/server/internal/files"
)

// davFS adapts the os.Root-backed data root to webdav.FileSystem. Deletes go
// to the trash like everywhere else.
type davFS struct{ fs *files.FS }

func davErr(err error) error {
	err = files.MapErr(err)
	if errors.Is(err, files.ErrEscape) || errors.Is(err, files.ErrInvalidPath) {
		return os.ErrPermission
	}
	return err
}

func (d davFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	rel, err := files.Clean(name)
	if err != nil {
		return davErr(err)
	}
	return davErr(d.fs.Root.Mkdir(rel, 0o755))
}

func (d davFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	rel, err := files.Clean(name)
	if err != nil {
		return nil, davErr(err)
	}
	f, err := d.fs.Root.OpenFile(rel, flag, 0o644)
	if err != nil {
		return nil, davErr(err)
	}
	return f, nil
}

func (d davFS) RemoveAll(ctx context.Context, name string) error {
	rel, err := files.Clean(name)
	if err != nil || rel == "." {
		return os.ErrPermission
	}
	_, err = d.fs.Delete(rel)
	return davErr(err)
}

func (d davFS) Rename(ctx context.Context, oldName, newName string) error {
	from, err := files.Clean(oldName)
	if err != nil {
		return davErr(err)
	}
	to, err := files.Clean(newName)
	if err != nil {
		return davErr(err)
	}
	if from == "." || to == "." {
		return os.ErrPermission
	}
	return davErr(d.fs.Root.Rename(from, to))
}

func (d davFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	rel, err := files.Clean(name)
	if err != nil {
		return nil, davErr(err)
	}
	fi, err := d.fs.Root.Stat(rel)
	return fi, davErr(err)
}

func (s *Server) davHandler() http.Handler {
	h := &webdav.Handler{
		Prefix:     "/dav",
		FileSystem: davFS{s.fs},
		LockSystem: webdav.NewMemLS(),
		Logger: func(r *http.Request, err error) {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				s.log.Debug("webdav", "method", r.Method, "path", r.URL.Path, "err", err)
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.basicAuth(w, r); !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="lite-cloud", charset="UTF-8"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		// Files read through WebDAV get the same sandbox as /api/fs/download:
		// an HTML or SVG file opened in a browser must not run scripts on our
		// origin (where the web UI's session cookie lives).
		w.Header().Set("Content-Security-Policy", fileCSP)
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if r.URL.Path == "/dav" {
			r.URL.Path = "/dav/"
		}
		h.ServeHTTP(w, r)
	})
}
