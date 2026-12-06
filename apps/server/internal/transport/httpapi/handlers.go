package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/platform/httpx"
	"docmind/server/internal/ports"
	"docmind/server/internal/usecase"
)

func (s *server) listKnowledgeBases(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	items, err := s.uc.KnowledgeBases.List(r.Context(), tc)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	out := make([]knowledgeBaseOut, len(items))
	for i, it := range items {
		out[i] = knowledgeBaseOf(it)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *server) createKnowledgeBase(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	var in knowledgeBaseCreate
	if !decode(w, r, &in) {
		return
	}
	if n := len([]rune(in.Slug)); n < 1 || n > 63 {
		invalid(w, "slug: must have between 1 and 63 characters")
		return
	}
	if n := len([]rune(in.Name)); n < 1 || n > 200 {
		invalid(w, "name: must have between 1 and 200 characters")
		return
	}
	kb, err := s.uc.KnowledgeBases.Create(r.Context(), tc, in.Slug, in.Name, in.Config)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, knowledgeBaseOf(usecase.KnowledgeBaseSummary{KnowledgeBase: kb}))
}

func (s *server) getKnowledgeBase(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	kb, err := s.uc.KnowledgeBases.Get(r.Context(), tc, r.PathValue("kb"))
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, knowledgeBaseOf(kb))
}

func (s *server) renameKnowledgeBase(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	var in knowledgeBaseRename
	if !decode(w, r, &in) {
		return
	}
	kb, err := s.uc.KnowledgeBases.Rename(r.Context(), tc, r.PathValue("kb"), in.Name)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, knowledgeBaseOf(kb))
}

func (s *server) deleteKnowledgeBase(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	confirm, ok := boolQuery(w, r, "confirm")
	if !ok {
		return
	}
	report, err := s.uc.KnowledgeBases.Delete(r.Context(), tc, r.PathValue("kb"), confirm)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, knowledgeBaseDeletionOf(report))
}

// intQuery reads an integer query parameter within [lo, hi].
func intQuery(w http.ResponseWriter, r *http.Request, name string, fallback, lo, hi int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < lo || v > hi {
		invalid(w, name+": must be a whole number between "+strconv.Itoa(lo)+" and "+strconv.Itoa(hi))
		return 0, false
	}
	return v, true
}

func boolQuery(w http.ResponseWriter, r *http.Request, name string) (bool, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return false, true
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		invalid(w, name+": must be true or false")
		return false, false
	}
	return v, true
}

func (s *server) listDocuments(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	limit, ok := intQuery(w, r, "limit", 100, 1, 500)
	if !ok {
		return
	}
	offset, ok := intQuery(w, r, "offset", 0, 0, 1<<31-1)
	if !ok {
		return
	}
	items, err := s.uc.Documents.List(r.Context(), tc, r.PathValue("kb"), limit, offset)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	out := make([]documentOut, len(items))
	for i, it := range items {
		out[i] = documentOf(it.Document, it.Version, nil, false)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *server) ingestDocument(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	limit := s.uc.Deps.Limits.MaxUploadBytes
	r.Body = http.MaxBytesReader(w, r.Body, limit+maxUploadOverhead)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, s.log, domain.QuotaExceeded("The upload is larger than the limit of %d bytes.", limit))
			return
		}
		invalid(w, "Send the file as multipart/form-data in the field 'file'.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		invalid(w, "file: field required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		invalid(w, "Could not read the uploaded file.")
		return
	}
	meta := map[string]any{}
	if raw := strings.TrimSpace(r.FormValue("metadata")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &meta); err != nil || meta == nil {
			writeError(w, s.log, domain.InvalidArgument("The field 'metadata' must be a JSON object."))
			return
		}
	}
	filename := header.Filename
	if filename == "" {
		filename = "upload"
	}
	res, err := s.uc.Ingestion.Submit(r.Context(), tc, usecase.SubmitInput{
		KnowledgeBase: r.PathValue("kb"),
		Raw: domain.RawDocument{
			Filename: filename, MimeType: header.Header.Get("Content-Type"), Data: data,
			SourceType: domain.SourceUpload, Metadata: meta,
		},
		Title: r.FormValue("title"), ExternalID: strings.TrimSpace(r.FormValue("external_id")),
	})
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, ingestOut{Job: jobOf(res.Job), DocumentID: res.Document.ID, Skipped: res.Skipped})
}

func (s *server) getDocument(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	includeText, ok := boolQuery(w, r, "include_text")
	if !ok {
		return
	}
	maxChars, ok := intQuery(w, r, "max_chars", 20_000, 1000, 100_000)
	if !ok {
		return
	}
	v, err := s.uc.Documents.Get(r.Context(), tc, r.PathValue("kb"), id, includeText, maxChars)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, documentOf(v.Document, v.Version, v.Text, v.Truncated))
}

func (s *server) renameDocument(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in documentRename
	if !decode(w, r, &in) {
		return
	}
	slug := r.PathValue("kb")
	if _, err := s.uc.Documents.Rename(r.Context(), tc, slug, id, in.Title); err != nil {
		writeError(w, s.log, err)
		return
	}
	v, err := s.uc.Documents.Get(r.Context(), tc, slug, id, false, 0)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, documentOf(v.Document, v.Version, nil, false))
}

func (s *server) deleteDocument(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	confirm, ok := boolQuery(w, r, "confirm")
	if !ok {
		return
	}
	report, err := s.uc.Documents.Delete(r.Context(), tc, r.PathValue("kb"), id, confirm)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, deletionOf(report))
}

func (s *server) search(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	var in searchIn
	if !decode(w, r, &in) {
		return
	}
	if in.Query == "" {
		invalid(w, "query: must not be empty")
		return
	}
	topK := 8
	if in.TopK != nil {
		if *in.TopK < 1 {
			invalid(w, "top_k: must be 1 or more")
			return
		}
		topK = *in.TopK
	}
	res, err := s.uc.Search.Execute(r.Context(), tc, usecase.SearchInput{
		KnowledgeBase: r.PathValue("kb"), Text: in.Query, TopK: topK, Filters: in.Filters, Rerank: in.Rerank,
	})
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, searchOf(res))
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	job, err := s.uc.Ingestion.Status(r.Context(), tc, id)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, jobOf(job))
}

func (s *server) usage(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	v, err := s.uc.Admin.Usage(r.Context(), tc)
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, usageOf(v))
}

func (s *server) auditEvents(w http.ResponseWriter, r *http.Request, tc domain.TenantContext) {
	limit, ok := intQuery(w, r, "limit", 100, 1, 1000)
	if !ok {
		return
	}
	q := r.URL.Query()
	events, err := s.uc.Admin.AuditEvents(r.Context(), tc, ports.AuditFilter{Action: q.Get("action"), Outcome: q.Get("outcome"), Limit: limit})
	if err != nil {
		writeError(w, s.log, err)
		return
	}
	out := make([]auditEventOut, len(events))
	for i, e := range events {
		out[i] = auditEventOf(e)
	}
	httpx.JSON(w, http.StatusOK, out)
}
