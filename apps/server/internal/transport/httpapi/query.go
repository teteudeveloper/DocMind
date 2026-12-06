package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"docmind/server/internal/domain"
	"docmind/server/internal/platform/httpx"
	"docmind/server/internal/usecase"
)

func (s *server) query(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	var in queryIn
	if !decode(w, r, &in) {
		return
	}
	if in.Question == "" {
		invalid(w, "question: must not be empty")
		return
	}
	qi := usecase.QueryInput{KnowledgeBase: r.PathValue("kb"), Question: in.Question, Filters: in.Filters}
	if in.TopK != nil {
		if *in.TopK < 1 {
			invalid(w, "top_k: must be 1 or more")
			return
		}
		qi.TopK = *in.TopK
	}
	if in.Language != nil {
		switch *in.Language {
		case "pt", "pt-BR", "en":
			qi.Language = *in.Language
		default:
			invalid(w, "language: must be one of pt, pt-BR, en")
			return
		}
	}
	if !in.Stream {
		a, err := s.uc.Answer.Execute(r.Context(), tc, qi)
		if err != nil {
			writeError(w, s.log, err)
			return
		}
		httpx.JSON(w, http.StatusOK, answerWithCitations{answerOut: answerOf(a), Citations: citationsOf(a.Citations)})
		return
	}
	s.streamAnswer(w, r, tc, qi)
}

// streamAnswer sends Server-Sent Events: delta, then replace (when the final text changed),
// citations and done; or error. Headers go out with the first event, so an error raised before
// it (validation, unknown base) is still a normal problem response.
func (s *server) streamAnswer(w http.ResponseWriter, r *http.Request, tc domain.TenantContext, qi usecase.QueryInput) {
	rc := http.NewResponseController(w)
	started := false
	send := func(event string, data any) error {
		if !started {
			h := w.Header()
			h.Set("Content-Type", "text/event-stream; charset=utf-8")
			h.Set("Cache-Control", "no-cache")
			h.Set("X-Accel-Buffering", "no")
			w.WriteHeader(http.StatusOK)
			started = true
		}
		payload, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload); err != nil {
			return err
		}
		return rc.Flush()
	}
	err := s.uc.Answer.Stream(r.Context(), tc, qi, func(ev usecase.AnswerEvent) error {
		if ev.Final == nil {
			return send("delta", map[string]string{"text": ev.Delta})
		}
		a := *ev.Final
		if ev.Replaced {
			if err := send("replace", map[string]string{"text": a.Text}); err != nil {
				return err
			}
		}
		if err := send("citations", citationsOf(a.Citations)); err != nil {
			return err
		}
		return send("done", answerOf(a))
	})
	if err == nil {
		return
	}
	if !started {
		writeError(w, s.log, err)
		return
	}
	if r.Context().Err() != nil {
		return // the client went away
	}
	var de *domain.Error
	if errors.As(err, &de) {
		_ = send("error", map[string]string{"code": string(de.Code), "message": de.Message})
		return
	}
	s.log.Error("stream failed", "error", err.Error())
	_ = send("error", map[string]string{"code": string(domain.CodeInternal), "message": "Unexpected error."})
}
