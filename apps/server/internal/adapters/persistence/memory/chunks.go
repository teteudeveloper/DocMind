package memory

import (
	"context"
	"sort"

	"docmind/server/internal/domain"
)

func (r *Repository) SaveChunks(_ context.Context, tc domain.TenantContext, version domain.DocumentVersion, drafts []domain.ChunkDraft, _ string) ([]domain.Chunk, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	doc, err := r.document(tc, version.DocumentID)
	if err != nil {
		return nil, err
	}
	d := r.s.tenant(tc.TenantID)
	for id, c := range d.chunks { // idempotent re-run of the step
		if c.DocumentVersionID == version.ID {
			delete(d.chunks, id)
		}
	}
	saved := make([]domain.Chunk, 0, len(drafts))
	for _, draft := range drafts {
		meta := cloneMeta(doc.Metadata)
		for k, v := range draft.Metadata {
			meta[k] = v
		}
		c := domain.Chunk{
			ID: domain.NewID(), TenantID: tc.TenantID, KnowledgeBaseID: doc.KnowledgeBaseID, DocumentID: doc.ID,
			DocumentVersionID: version.ID, Ordinal: draft.Ordinal, Text: draft.Text, TokenCount: draft.TokenCount,
			StartOffset: draft.StartOffset, EndOffset: draft.EndOffset, Page: draft.Page, Section: draft.Section,
			Metadata: meta, DocumentTitle: doc.Title,
		}
		d.chunks[c.ID] = c
		saved = append(saved, c)
	}
	return saved, nil
}

func (r *Repository) GetChunks(_ context.Context, tc domain.TenantContext, ids []domain.ID) ([]domain.Chunk, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	out := make([]domain.Chunk, 0, len(ids))
	for _, id := range ids {
		if c, ok := d.chunks[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *Repository) ListChunks(_ context.Context, tc domain.TenantContext, versionID domain.ID) ([]domain.Chunk, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	out := make([]domain.Chunk, 0)
	for _, c := range r.s.tenant(tc.TenantID).chunks {
		if c.DocumentVersionID == versionID {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ordinal < out[j].Ordinal })
	return out, nil
}
