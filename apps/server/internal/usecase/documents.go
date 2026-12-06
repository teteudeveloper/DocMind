package usecase

import (
	"context"
	"strings"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Limits of document reads and listings.
const (
	DefaultDocumentChars = 20_000
	MaxListLimit         = 500
)

// DocumentView is a document, its current version and optionally its text.
type DocumentView struct {
	Document  domain.Document
	Version   *domain.DocumentVersion
	Text      *string
	Truncated bool
}

// Documents holds the document use cases.
type Documents struct{ deps *Deps }

func (u *Documents) inBase(ctx context.Context, tc domain.TenantContext, slug string, id domain.ID) (domain.KnowledgeBase, domain.Document, error) {
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, slug)
	if err != nil {
		return kb, domain.Document{}, err
	}
	doc, err := u.deps.Repository.GetDocument(ctx, tc, id)
	if err != nil {
		return kb, doc, err
	}
	if doc.KnowledgeBaseID != kb.ID {
		return kb, doc, domain.NotFound("Document does not exist.")
	}
	return kb, doc, nil
}

// Get reads a document. With includeText it returns at most maxChars code points of its text.
func (u *Documents) Get(ctx context.Context, tc domain.TenantContext, slug string, id domain.ID, includeText bool, maxChars int) (DocumentView, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return DocumentView{}, err
	}
	kb, doc, err := u.inBase(ctx, tc, slug, id)
	if err != nil {
		return DocumentView{}, err
	}
	version, err := u.deps.Repository.GetCurrentVersion(ctx, tc, id)
	if err != nil {
		return DocumentView{}, err
	}
	if !includeText || version == nil {
		return DocumentView{Document: doc, Version: version}, nil
	}
	raw, err := u.deps.ObjectStorage.Get(ctx, tc, TextKey(kb.ID, id, version.ContentHash))
	if err != nil {
		return DocumentView{}, err
	}
	runes := []rune(string(raw))
	limit := max(1, maxChars)
	text := string(runes[:min(limit, len(runes))])
	return DocumentView{Document: doc, Version: version, Text: &text, Truncated: len(runes) > limit}, nil
}

// List returns the documents of a base, newest first.
func (u *Documents) List(ctx context.Context, tc domain.TenantContext, slug string, limit, offset int) ([]ports.DocumentListing, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return nil, err
	}
	if limit < 1 || limit > MaxListLimit {
		return nil, domain.InvalidArgument("The limit must be between 1 and %d.", MaxListLimit)
	}
	if offset < 0 {
		return nil, domain.InvalidArgument("The offset must be 0 or more.")
	}
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, slug)
	if err != nil {
		return nil, err
	}
	return u.deps.Repository.ListDocuments(ctx, tc, kb.ID, limit, offset)
}

// Rename changes the title of a document.
func (u *Documents) Rename(ctx context.Context, tc domain.TenantContext, slug string, id domain.ID, title string) (domain.Document, error) {
	if err := tc.Require(domain.RoleWriter); err != nil {
		return domain.Document{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 500 {
		return domain.Document{}, domain.InvalidArgument("The title must have 1 to 500 characters.")
	}
	if _, _, err := u.inBase(ctx, tc, slug, id); err != nil {
		return domain.Document{}, err
	}
	doc, err := u.deps.Repository.RenameDocument(ctx, tc, id, title)
	if err != nil {
		return domain.Document{}, err
	}
	_ = u.deps.audit(ctx, tc, "document.rename", domain.OutcomeSuccess, "document", id.String(), map[string]any{"title": title})
	return doc, nil
}

// Delete removes a document. Without confirm it returns a preview and changes nothing.
func (u *Documents) Delete(ctx context.Context, tc domain.TenantContext, slug string, id domain.ID, confirm bool) (domain.DeletionReport, error) {
	if err := tc.Require(domain.RoleAdmin); err != nil {
		return domain.DeletionReport{}, err
	}
	kb, _, err := u.inBase(ctx, tc, slug, id)
	if err != nil {
		return domain.DeletionReport{}, err
	}
	report, _, err := u.deps.Repository.DeleteDocument(ctx, tc, id, !confirm)
	if err != nil {
		return domain.DeletionReport{}, err
	}
	if confirm {
		if _, err := u.deps.ObjectStorage.DeletePrefix(ctx, tc, DocumentPrefix(kb.ID, id)); err != nil {
			return domain.DeletionReport{}, err
		}
	}
	outcome := domain.OutcomePreview
	if confirm {
		outcome = domain.OutcomeSuccess
	}
	_ = u.deps.audit(ctx, tc, "document.delete", outcome, "document", id.String(),
		map[string]any{"chunks": report.Chunks, "versions": report.Versions})
	return report, nil
}
