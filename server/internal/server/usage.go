package server

import (
	"net/http"

	"github.com/3ig/lite-cloud/server/internal/files"
)

// handleUsage reports how full the disk holding the served folder is. It is
// the whole filesystem, not just lite-cloud's files: other data on the same
// disk counts as used too, and so does the trash (it lives on the same disk).
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	total, used, free, err := files.DiskUsage(s.cfg.DataRoot)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]uint64{"total": total, "used": used, "free": free})
}
