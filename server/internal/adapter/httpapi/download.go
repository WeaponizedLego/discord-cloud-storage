package httpapi

import (
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// inlineSafe are types a browser may render inline on our origin. Anything
// that can run script (HTML, SVG, XML...) is always served as a download.
func inlineSafe(mimeType string) bool {
	t, _, _ := mime.ParseMediaType(mimeType)
	switch {
	case t == "image/svg+xml":
		return false
	case strings.HasPrefix(t, "image/"), strings.HasPrefix(t, "video/"), strings.HasPrefix(t, "audio/"):
		return true
	case t == "application/pdf", t == "text/plain":
		return true
	}
	return false
}

func (s *Server) downloadNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.files.OpenFile(r.Context(), userFrom(r.Context()).ID, domain.NodeID(r.PathValue("nodeId")))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.serveFile(w, r, n, r.URL.Query().Get("inline") == "true")
}

func (s *Server) downloadShared(w http.ResponseWriter, r *http.Request) {
	n, _, err := s.files.ResolveShare(r.Context(), r.PathValue("token"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.serveFile(w, r, n, r.URL.Query().Get("inline") == "true")
}

// serveFile streams a file, honouring a single byte range.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, n domain.Node, inline bool) {
	from, to, partial, err := parseRange(r.Header.Get("Range"), n.Size)
	if err != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", n.Size))
		s.writeError(w, r, err)
		return
	}
	h := w.Header()
	mimeType := n.Mime
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	disposition := "attachment"
	if inline && inlineSafe(mimeType) {
		disposition = "inline"
	}
	h.Set("Content-Type", mimeType)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": n.Name}))
	h.Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'; sandbox")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "private, max-age=3600")
	// Content never changes for a node, so its ID is a strong validator.
	h.Set("ETag", `"`+string(n.ID)+`"`)

	status := http.StatusOK
	length := n.Size
	if partial {
		status = http.StatusPartialContent
		length = to - from + 1
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, n.Size))
	}
	h.Set("Content-Length", strconv.FormatInt(length, 10))
	w.WriteHeader(status)
	if r.Method == http.MethodHead || length == 0 {
		return
	}
	if err := s.files.WriteRange(r.Context(), n, from, to, w); err != nil && r.Context().Err() == nil {
		// Headers are gone; all we can do is cut the stream and log.
		s.cfg.Log.Warn("download aborted", "node", n.ID, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// parseRange understands one range ("bytes=a-b", "bytes=a-", "bytes=-n").
// Anything else (no header, several ranges, garbage) means the whole file.
func parseRange(header string, size int64) (from, to int64, partial bool, err error) {
	whole := func() (int64, int64, bool, error) { return 0, max(size-1, 0), false, nil }
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return whole()
	}
	a, b, ok := strings.Cut(strings.TrimSpace(spec), "-")
	if !ok {
		return whole()
	}
	unsatisfiable := fmt.Errorf("range %q of %d bytes: %w", header, size, domain.ErrRangeNotSatisfiable)
	switch a {
	case "": // suffix: the last n bytes
		n, perr := strconv.ParseInt(b, 10, 64)
		if perr != nil || n <= 0 {
			return whole()
		}
		if size == 0 {
			return 0, 0, false, unsatisfiable
		}
		return max(size-n, 0), size - 1, true, nil
	default:
		start, perr := strconv.ParseInt(a, 10, 64)
		if perr != nil || start < 0 {
			return whole()
		}
		if start >= size {
			return 0, 0, false, unsatisfiable
		}
		end := size - 1
		if b != "" {
			e, perr := strconv.ParseInt(b, 10, 64)
			if perr != nil || e < start {
				return whole()
			}
			end = min(e, size-1)
		}
		return start, end, true, nil
	}
}
