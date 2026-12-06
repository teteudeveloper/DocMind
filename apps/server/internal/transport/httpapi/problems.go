package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"docmind/server/internal/domain"
)

// problem is an RFC 9457 problem details body, with the DocMind error code.
type problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail"`
	Code      string `json:"code"`
	Retryable bool   `json:"retryable"`
}

func writeProblem(w http.ResponseWriter, status int, title, detail, code string, retryable bool, retryAfter *int) {
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	if status == http.StatusUnauthorized {
		h.Set("WWW-Authenticate", "Bearer")
	}
	if retryAfter != nil {
		h.Set("Retry-After", strconv.Itoa(*retryAfter))
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{Type: "about:blank", Title: title, Status: status, Detail: detail, Code: code, Retryable: retryable})
}

// writeError maps an error to a problem. Unknown errors are logged and hidden.
func writeError(w http.ResponseWriter, log *slog.Logger, err error) {
	var de *domain.Error
	if errors.As(err, &de) {
		var retryAfter *int
		if v, ok := de.Details["retry_after_seconds"]; ok {
			if f, ok := toFloat(v); ok {
				n := int(math.Ceil(f))
				retryAfter = &n
			}
		}
		writeProblem(w, de.Status, de.Kind, de.Message, string(de.Code), de.Retryable, retryAfter)
		return
	}
	log.Error("unhandled error", "error", err.Error())
	writeProblem(w, http.StatusInternalServerError, "InternalError", "Unexpected error.", string(domain.CodeInternal), true, nil)
}

func invalid(w http.ResponseWriter, detail string) {
	writeProblem(w, http.StatusUnprocessableEntity, "InvalidArgument", detail, string(domain.CodeInvalidArgument), false, nil)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
