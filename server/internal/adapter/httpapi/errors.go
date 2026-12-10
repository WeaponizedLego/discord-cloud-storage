package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// statusFor is the one place domain errors become HTTP statuses.
func statusFor(err error) (int, ErrorCode) {
	switch {
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, Unauthorized
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, Forbidden
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, NotFound
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, Conflict
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, BadRequest
	case errors.Is(err, domain.ErrRangeNotSatisfiable):
		return http.StatusRequestedRangeNotSatisfiable, RangeNotSatisfiable
	case errors.Is(err, domain.ErrUpstream):
		return http.StatusBadGateway, Upstream
	default:
		return http.StatusInternalServerError, Internal
	}
}

func badRequest(err error) error {
	return fmt.Errorf("%w: %w", domain.ErrInvalid, err)
}

// writeError renders err as the API's Error JSON.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return // the client left; nobody is listening
	}
	status, code := statusFor(err)
	msg := err.Error()
	switch status {
	case http.StatusInternalServerError:
		s.cfg.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		msg = "internal error"
	case http.StatusBadGateway:
		s.cfg.Log.Warn("upstream failure", "path", r.URL.Path, "err", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Error{Code: code, Message: msg})
}
