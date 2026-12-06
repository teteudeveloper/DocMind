package mcp

import (
	"context"
	"regexp"
	"strings"

	"docmind/server/internal/domain"
)

const (
	jsonMime = "application/json"
	// MaxDocumentChars bounds the text of the document resource.
	MaxDocumentChars = 100_000
	kbTemplate       = "docmind://kb/{slug}"
	documentTemplate = "docmind://kb/{slug}/documents/{document_id}"
	notFoundMessage  = "The resource does not exist."
)

var resourceURIRE = regexp.MustCompile(`^docmind://kb/([a-z0-9][a-z0-9-]{0,62})` +
	`(?:/documents/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}))?$`)

func resourceTemplates() []any {
	return []any{
		object{"name": "knowledge_base", "uriTemplate": kbTemplate, "description": "Metadados da base e contagem de documentos.", "mimeType": jsonMime},
		object{"name": "document", "uriTemplate": documentTemplate, "description": "Metadados do documento e texto extraído, até 100000 caracteres.", "mimeType": jsonMime},
	}
}

func templateOf(uri string) string {
	if strings.HasPrefix(uri, "docmind://kb/") {
		if strings.Contains(uri, "/documents/") {
			return documentTemplate
		}
		return kbTemplate
	}
	return "unknown"
}

// listResources returns the knowledge bases of the tenant, never the documents.
func (s *Server) listResources(ctx context.Context, tc domain.TenantContext) ([]any, error) {
	items, err := s.uc.KnowledgeBases.List(ctx, tc)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(items))
	for i, it := range items {
		kb := it.KnowledgeBase
		out[i] = object{"uri": "docmind://kb/" + kb.Slug, "name": kb.Slug, "title": kb.Name, "mimeType": jsonMime}
	}
	return out, nil
}

// readResource returns the JSON content of a resource. A URI of another tenant fails like a
// URI that does not exist.
func (s *Server) readResource(ctx context.Context, tc domain.TenantContext, uri string) (object, error) {
	m := resourceURIRE.FindStringSubmatch(uri)
	if m == nil {
		return nil, domain.NotFound(notFoundMessage)
	}
	if m[2] == "" {
		sum, err := s.uc.KnowledgeBases.Get(ctx, tc, m[1])
		if err != nil {
			return nil, err
		}
		kb := sum.KnowledgeBase
		return object{"slug": kb.Slug, "name": kb.Name, "language": kb.Language(), "document_count": sum.DocumentCount, "updated_at": iso(kb.UpdatedAt)}, nil
	}
	id, err := domain.ParseID(m[2], "document_id")
	if err != nil {
		return nil, domain.NotFound(notFoundMessage)
	}
	v, err := s.uc.Documents.Get(ctx, tc, m[1], id, true, MaxDocumentChars)
	if err != nil {
		return nil, err
	}
	return object{"document": documentPayload(v)}, nil
}
