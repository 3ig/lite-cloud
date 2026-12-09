package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/3ig/lite-cloud/server/internal/files"
)

// queryPath reads ?path= and converts it to a root-relative path.
func queryPath(r *http.Request) (string, error) {
	return files.Clean(r.URL.Query().Get("path"))
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	self, fi, err := s.fs.Stat(rel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !fi.IsDir() {
		s.fail(w, r, files.ErrNotDir)
		return
	}
	entries, err := s.fs.List(rel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": files.APIPath(rel), "entry": self, "entries": s.withThumbs(entries)})
}

// listEntry adds the "thumb" hint to an entry.
type listEntry struct {
	files.Entry
	Thumb bool `json:"thumb"`
}

func (s *Server) withThumbs(es []files.Entry) []listEntry {
	out := make([]listEntry, len(es))
	for i, e := range es {
		out[i] = listEntry{e, e.Type == "file" && s.thumbs.Supported(e.Name)}
	}
	return out
}

func (s *Server) handleStat(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e, _, err := s.fs.Stat(rel)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listEntry{e, e.Type == "file" && s.thumbs.Supported(e.Name)})
}

func (s *Server) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Parents bool   `json:"parents"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	rel, err := files.Clean(body.Path)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e, err := s.fs.Mkdir(rel, body.Parents)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	from, err := files.Clean(body.From)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	to, err := files.Clean(body.To)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e, err := s.fs.Move(from, to, body.Overwrite)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string   `json:"path"`
		Paths []string `json:"paths"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	paths := body.Paths
	if body.Path != "" {
		paths = append([]string{body.Path}, paths...)
	}
	if len(paths) == 0 {
		s.fail(w, r, badRequest("path or paths is required"))
		return
	}
	items := []files.TrashItem{}
	for _, p := range paths {
		rel, err := files.Clean(p)
		if err == nil {
			var it files.TrashItem
			it, err = s.fs.Delete(rel)
			if err == nil {
				items = append(items, it)
				continue
			}
		}
		if len(paths) == 1 {
			s.fail(w, r, err)
			return
		}
		// Multi-delete: report what was done before the failure.
		var eb errorBody
		eb.Error.Code, eb.Error.Message = "partial_failure", p+": "+err.Error()
		writeJSON(w, http.StatusMultiStatus, map[string]any{"trashed": items, "error": eb.Error})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trashed": items})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := serveFile(w, r, s.fs.Root, rel, r.URL.Query().Get("inline") == "1"); err != nil {
		s.fail(w, r, err)
	}
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.serveThumb(w, r, s.fs.Root, rel)
}

func (s *Server) handleZip(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.serveZip(w, r, s.fs.Root, rel, ""); err != nil {
		s.fail(w, r, err)
	}
}

// handleSearch streams NDJSON: one {"entry":{...}} line per match, then a
// final {"done":true,...} line.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	rel, err := queryPath(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	terms := strings.Fields(q)
	if len(terms) == 0 {
		s.fail(w, r, badRequest("q is required"))
		return
	}
	limit := 500
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		limit = min(l, 5000)
	}
	if _, fi, err := s.fs.Stat(rel); err != nil {
		s.fail(w, r, err)
		return
	} else if !fi.IsDir() {
		s.fail(w, r, files.ErrNotDir)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	count, truncated := 0, false
	lastFlush := time.Now()
	err = s.fs.Search(r.Context(), rel, terms, func(e files.Entry) bool {
		if count >= limit {
			truncated = true
			return false
		}
		count++
		if enc.Encode(map[string]any{"entry": listEntry{e, e.Type == "file" && s.thumbs.Supported(e.Name)}}) != nil {
			return false
		}
		if count%50 == 0 || time.Since(lastFlush) > 300*time.Millisecond {
			rc.Flush()
			lastFlush = time.Now()
		}
		return true
	})
	final := map[string]any{"done": true, "count": count, "truncated": truncated}
	if err != nil && r.Context().Err() == nil {
		final["error"] = err.Error()
	}
	enc.Encode(final)
}

// ---- uploads ----

func (s *Server) handleUploadCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path      string     `json:"path"`
		Size      *int64     `json:"size"`
		Overwrite bool       `json:"overwrite"`
		MTime     *time.Time `json:"mtime"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.Size == nil || *body.Size < 0 {
		s.fail(w, r, badRequest("size is required"))
		return
	}
	rel, err := files.Clean(body.Path)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	up, err := s.uploads.Create(authFrom(r).User.ID, rel, *body.Size, body.Overwrite, body.MTime)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, up)
}

func (s *Server) handleUploadList(w http.ResponseWriter, r *http.Request) {
	ups, err := s.uploads.List(authFrom(r).User.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uploads": ups})
}

func (s *Server) handleUploadGet(w http.ResponseWriter, r *http.Request) {
	up, err := s.uploads.Get(authFrom(r).User.ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, up)
}

func (s *Server) handleUploadChunk(w http.ResponseWriter, r *http.Request) {
	offStr := r.Header.Get("Upload-Offset")
	if offStr == "" {
		offStr = r.URL.Query().Get("offset")
	}
	offset, err := strconv.ParseInt(offStr, 10, 64)
	if err != nil || offset < 0 {
		s.fail(w, r, badRequest("Upload-Offset header is required"))
		return
	}
	if r.ContentLength < 0 {
		writeError(w, http.StatusLengthRequired, "length_required", "Content-Length is required")
		return
	}
	if r.ContentLength > files.MaxChunkSize {
		s.fail(w, r, files.ErrTooLarge)
		return
	}
	body := http.MaxBytesReader(w, r.Body, files.MaxChunkSize)
	up, err := s.uploads.WriteChunk(authFrom(r).User.ID, r.PathValue("id"), offset, r.ContentLength,
		body, r.Header.Get("Upload-Checksum-SHA256"))
	if err != nil {
		if up != nil && (errors.Is(err, files.ErrOffsetMismatch) || errors.Is(err, files.ErrUploadDone)) {
			code := "offset_mismatch"
			if errors.Is(err, files.ErrUploadDone) {
				code = "upload_done"
			}
			var eb errorBody
			eb.Error.Code, eb.Error.Message = code, err.Error()
			writeJSON(w, http.StatusConflict, map[string]any{"error": eb.Error, "upload": up})
			return
		}
		if up != nil && up.Offset == up.Size && !up.Done {
			// All bytes are in, but moving into place failed (e.g. exists).
			var eb errorBody
			s.failBody(&eb, err)
			writeJSON(w, s.statusFor(err), map[string]any{"error": eb.Error, "upload": up})
			return
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, up)
}

// statusFor and failBody render the few errors that can happen when a
// complete upload is moved into place.
func (s *Server) statusFor(err error) int {
	switch {
	case errors.Is(err, files.ErrParentMissing), errors.Is(err, files.ErrNotDir):
		return http.StatusConflict
	case errors.Is(err, files.ErrEscape):
		return http.StatusForbidden
	case errors.Is(err, fs.ErrExist):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

func (s *Server) failBody(eb *errorBody, err error) {
	eb.Error.Message = err.Error()
	switch {
	case errors.Is(err, files.ErrParentMissing):
		eb.Error.Code = "parent_missing"
	case errors.Is(err, files.ErrEscape):
		eb.Error.Code = "forbidden_path"
	case errors.Is(err, fs.ErrExist):
		eb.Error.Code, eb.Error.Message = "exists", "destination already exists"
	default:
		eb.Error.Code = "internal"
		s.log.Error("finish upload", "err", err)
	}
}

func (s *Server) handleUploadComplete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Overwrite bool `json:"overwrite"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	up, err := s.uploads.Complete(authFrom(r).User.ID, r.PathValue("id"), body.Overwrite)
	if err != nil {
		if up != nil {
			var eb errorBody
			if errors.Is(err, files.ErrOffsetMismatch) {
				eb.Error.Code, eb.Error.Message = "offset_mismatch", "upload is not complete"
				writeJSON(w, http.StatusConflict, map[string]any{"error": eb.Error, "upload": up})
				return
			}
			s.failBody(&eb, err)
			writeJSON(w, s.statusFor(err), map[string]any{"error": eb.Error, "upload": up})
			return
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, up)
}

func (s *Server) handleUploadCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.uploads.Cancel(authFrom(r).User.ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- trash ----

func (s *Server) handleTrashList(w http.ResponseWriter, r *http.Request) {
	items, err := s.fs.ListTrash()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "retention_days": s.cfg.TrashDays})
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To string `json:"to"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	to := ""
	if body.To != "" {
		var err error
		if to, err = files.Clean(body.To); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	e, err := s.fs.Restore(r.PathValue("id"), to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	if err := s.fs.PurgeTrash(r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTrashEmpty(w http.ResponseWriter, r *http.Request) {
	if err := s.fs.EmptyTrash(); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
