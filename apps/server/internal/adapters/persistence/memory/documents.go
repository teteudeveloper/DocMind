package memory

import (
	"context"
	"sort"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

func (r *Repository) UpsertDocument(_ context.Context, tc domain.TenantContext, in ports.UpsertDocumentInput) (domain.Document, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if _, err := r.kbByID(tc, in.KnowledgeBaseID); err != nil {
		return domain.Document{}, err
	}
	d := r.s.tenant(tc.TenantID)
	if in.ExternalID != nil {
		for id, doc := range d.documents {
			if doc.KnowledgeBaseID == in.KnowledgeBaseID && doc.ExternalID != nil && *doc.ExternalID == *in.ExternalID {
				doc.Title, doc.MimeType, doc.SourceType, doc.SourceURI = in.Title, in.MimeType, in.SourceType, in.SourceURI
				doc.Metadata = cloneMeta(in.Metadata)
				doc.UpdatedAt = r.s.stamp()
				d.documents[id] = doc
				return doc, nil
			}
		}
	}
	doc := domain.Document{
		ID: domain.NewID(), TenantID: tc.TenantID, KnowledgeBaseID: in.KnowledgeBaseID, Title: in.Title,
		MimeType: in.MimeType, SourceType: in.SourceType, ExternalID: in.ExternalID, SourceURI: in.SourceURI,
		Metadata: cloneMeta(in.Metadata), CreatedAt: r.s.stamp(), UpdatedAt: r.s.stamp(),
	}
	d.documents[doc.ID] = doc
	return doc, nil
}

func (r *Repository) GetDocument(_ context.Context, tc domain.TenantContext, id domain.ID) (domain.Document, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.document(tc, id)
}

func (r *Repository) document(tc domain.TenantContext, id domain.ID) (domain.Document, error) {
	doc, ok := r.s.tenant(tc.TenantID).documents[id]
	if !ok {
		return domain.Document{}, domain.NotFound("Document does not exist.")
	}
	return doc, nil
}

func (r *Repository) FindDocument(_ context.Context, tc domain.TenantContext, kbID domain.ID, externalID string) (*domain.Document, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	for _, doc := range r.s.tenant(tc.TenantID).documents {
		if doc.KnowledgeBaseID == kbID && doc.ExternalID != nil && *doc.ExternalID == externalID {
			return &doc, nil
		}
	}
	return nil, nil
}

func (r *Repository) ListDocuments(_ context.Context, tc domain.TenantContext, kbID domain.ID, limit, offset int) ([]ports.DocumentListing, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	var docs []domain.Document
	for _, doc := range d.documents {
		if doc.KnowledgeBaseID == kbID {
			docs = append(docs, doc)
		}
	}
	// Newest first; v7 ids grow with time, so they break ties in the same order.
	sort.Slice(docs, func(i, j int) bool {
		ti, tj := docs[i].CreatedAt, docs[j].CreatedAt
		if ti != nil && tj != nil && !ti.Equal(*tj) {
			return ti.After(*tj)
		}
		return docs[i].ID.String() > docs[j].ID.String()
	})
	out := make([]ports.DocumentListing, 0)
	for i := offset; i < len(docs) && len(out) < limit; i++ {
		item := ports.DocumentListing{Document: docs[i]}
		if docs[i].CurrentVersionID != nil {
			if v, ok := d.versions[*docs[i].CurrentVersionID]; ok {
				item.Version = &v
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (r *Repository) RenameDocument(_ context.Context, tc domain.TenantContext, id domain.ID, title string) (domain.Document, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	doc, err := r.document(tc, id)
	if err != nil {
		return domain.Document{}, err
	}
	d := r.s.tenant(tc.TenantID)
	doc.Title, doc.UpdatedAt = title, r.s.stamp()
	d.documents[id] = doc
	for cid, c := range d.chunks {
		if c.DocumentID == id {
			c.DocumentTitle = title
			d.chunks[cid] = c
		}
	}
	return doc, nil
}

func (r *Repository) CreateVersion(_ context.Context, tc domain.TenantContext, in ports.CreateVersionInput) (domain.DocumentVersion, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if _, err := r.document(tc, in.DocumentID); err != nil {
		return domain.DocumentVersion{}, err
	}
	d := r.s.tenant(tc.TenantID)
	number := 0
	for _, v := range d.versions {
		if v.DocumentID == in.DocumentID && v.Version > number {
			number = v.Version
		}
	}
	v := domain.DocumentVersion{
		ID: domain.NewID(), TenantID: tc.TenantID, DocumentID: in.DocumentID, Version: number + 1,
		ContentHash: in.ContentHash, StorageKey: in.StorageKey, SizeBytes: in.SizeBytes, Status: domain.VersionIndexing,
	}
	d.versions[v.ID] = v
	return v, nil
}

func (r *Repository) GetVersion(_ context.Context, tc domain.TenantContext, id domain.ID) (domain.DocumentVersion, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	v, ok := r.s.tenant(tc.TenantID).versions[id]
	if !ok {
		return domain.DocumentVersion{}, domain.NotFound("Document version does not exist.")
	}
	return v, nil
}

func (r *Repository) GetCurrentVersion(_ context.Context, tc domain.TenantContext, documentID domain.ID) (*domain.DocumentVersion, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	doc, err := r.document(tc, documentID)
	if err != nil {
		return nil, err
	}
	if doc.CurrentVersionID == nil {
		return nil, nil
	}
	v, ok := r.s.tenant(tc.TenantID).versions[*doc.CurrentVersionID]
	if !ok {
		return nil, nil
	}
	return &v, nil
}

func (r *Repository) MarkVersionFailed(_ context.Context, tc domain.TenantContext, versionID domain.ID) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	v, ok := d.versions[versionID]
	if !ok {
		return domain.NotFound("Document version does not exist.")
	}
	v.Status = domain.VersionFailed
	d.versions[versionID] = v
	return nil
}
