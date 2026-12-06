package memory

import (
	"context"
	"sort"

	"docmind/server/internal/domain"
)

func (r *Repository) CreateKnowledgeBase(_ context.Context, tc domain.TenantContext, slug, name string, cfg domain.KnowledgeBaseConfig) (domain.KnowledgeBase, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	for _, kb := range d.kbs {
		if kb.Slug == slug {
			return domain.KnowledgeBase{}, domain.Conflict("Knowledge base '%s' already exists.", slug)
		}
	}
	space := domain.EmbeddingSpace{
		ID: domain.NewID(), TenantID: tc.TenantID, Provider: cfg.Embeddings.Provider, Model: cfg.Embeddings.Model,
		Dimension: cfg.Embeddings.Dimension, Version: 1, Distance: domain.DistanceCosine, Status: domain.SpaceActive,
	}
	kb := domain.KnowledgeBase{
		ID: domain.NewID(), TenantID: tc.TenantID, Slug: slug, Name: name, Config: cfg,
		ActiveEmbeddingSpaceID: space.ID, UpdatedAt: r.s.stamp(),
	}
	d.spaces[space.ID] = space
	d.kbs[kb.ID] = kb
	return kb, nil
}

func (r *Repository) GetKnowledgeBase(_ context.Context, tc domain.TenantContext, slug string) (domain.KnowledgeBase, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	for _, kb := range r.s.tenant(tc.TenantID).kbs {
		if kb.Slug == slug {
			return kb, nil
		}
	}
	return domain.KnowledgeBase{}, domain.NotFound("Knowledge base '%s' does not exist.", slug)
}

func (r *Repository) GetKnowledgeBaseByID(_ context.Context, tc domain.TenantContext, id domain.ID) (domain.KnowledgeBase, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.kbByID(tc, id)
}

func (r *Repository) kbByID(tc domain.TenantContext, id domain.ID) (domain.KnowledgeBase, error) {
	kb, ok := r.s.tenant(tc.TenantID).kbs[id]
	if !ok {
		return domain.KnowledgeBase{}, domain.NotFound("Knowledge base does not exist.")
	}
	return kb, nil
}

func (r *Repository) ListKnowledgeBases(_ context.Context, tc domain.TenantContext) ([]domain.KnowledgeBase, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	out := make([]domain.KnowledgeBase, 0)
	for _, kb := range r.s.tenant(tc.TenantID).kbs {
		out = append(out, kb)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

func (r *Repository) CountDocuments(_ context.Context, tc domain.TenantContext, kbID domain.ID) (int, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	n := 0
	for _, doc := range r.s.tenant(tc.TenantID).documents {
		if doc.KnowledgeBaseID == kbID {
			n++
		}
	}
	return n, nil
}

func (r *Repository) GetUsage(_ context.Context, tc domain.TenantContext) (domain.TenantUsage, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	u := domain.TenantUsage{Documents: len(d.documents)}
	for _, v := range d.versions {
		if v.Status == domain.VersionIndexing || v.Status == domain.VersionPublished {
			u.Bytes += v.SizeBytes
		}
	}
	return u, nil
}

func (r *Repository) GetEmbeddingSpace(_ context.Context, tc domain.TenantContext, id domain.ID) (domain.EmbeddingSpace, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	space, ok := r.s.tenant(tc.TenantID).spaces[id]
	if !ok {
		return domain.EmbeddingSpace{}, domain.NotFound("Embedding space does not exist.")
	}
	return space, nil
}

func (r *Repository) RenameKnowledgeBase(_ context.Context, tc domain.TenantContext, id domain.ID, name string) (domain.KnowledgeBase, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	kb, err := r.kbByID(tc, id)
	if err != nil {
		return domain.KnowledgeBase{}, err
	}
	kb.Name = name
	kb.UpdatedAt = r.s.stamp()
	r.s.tenant(tc.TenantID).kbs[id] = kb
	return kb, nil
}

func (r *Repository) DeleteKnowledgeBase(_ context.Context, tc domain.TenantContext, id domain.ID, dryRun bool) (domain.KnowledgeBaseDeletionReport, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	kb, err := r.kbByID(tc, id)
	if err != nil {
		return domain.KnowledgeBaseDeletionReport{}, err
	}
	d := r.s.tenant(tc.TenantID)
	report := domain.KnowledgeBaseDeletionReport{KnowledgeBaseID: id, Executed: !dryRun}
	docs := map[domain.ID]bool{}
	for did, doc := range d.documents {
		if doc.KnowledgeBaseID == id {
			docs[did] = true
		}
	}
	report.Documents = len(docs)
	var versions, chunks []domain.ID
	for vid, v := range d.versions {
		if docs[v.DocumentID] {
			versions = append(versions, vid)
		}
	}
	for cid, c := range d.chunks {
		if c.KnowledgeBaseID == id {
			chunks = append(chunks, cid)
		}
	}
	report.Versions, report.Chunks = len(versions), len(chunks)
	report.Embeddings = len(d.vectors[kb.ActiveEmbeddingSpaceID])
	if dryRun {
		return report, nil
	}
	for _, cid := range chunks {
		delete(d.chunks, cid)
		delete(d.published, cid)
	}
	for _, vid := range versions {
		delete(d.versions, vid)
	}
	for did := range docs {
		delete(d.documents, did)
	}
	for jid, job := range d.jobs {
		if job.KnowledgeBaseID != nil && *job.KnowledgeBaseID == id && job.Status != domain.JobRunning {
			delete(d.jobs, jid)
		}
	}
	delete(d.vectors, kb.ActiveEmbeddingSpaceID)
	delete(d.spaces, kb.ActiveEmbeddingSpaceID)
	delete(d.kbs, id)
	return report, nil
}
