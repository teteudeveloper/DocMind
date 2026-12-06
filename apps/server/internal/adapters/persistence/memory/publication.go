package memory

import (
	"context"
	"sort"

	"docmind/server/internal/domain"
)

func (r *Repository) PublishVersion(_ context.Context, tc domain.TenantContext, versionID domain.ID) error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	d := r.s.tenant(tc.TenantID)
	v, ok := d.versions[versionID]
	if !ok {
		return domain.NotFound("Document version does not exist.")
	}
	doc := d.documents[v.DocumentID]
	if doc.CurrentVersionID != nil && *doc.CurrentVersionID != versionID {
		old := d.versions[*doc.CurrentVersionID]
		old.Status = domain.VersionSuperseded
		d.versions[old.ID] = old
		for id, c := range d.chunks {
			if c.DocumentVersionID == old.ID {
				delete(d.published, id)
			}
		}
	}
	for id, c := range d.chunks {
		if c.DocumentVersionID == versionID {
			d.published[id] = true
		}
	}
	v.Status = domain.VersionPublished
	d.versions[versionID] = v
	doc.CurrentVersionID, doc.UpdatedAt = &v.ID, r.s.stamp()
	d.documents[doc.ID] = doc
	kb := d.kbs[doc.KnowledgeBaseID]
	kb.Epoch++
	kb.UpdatedAt = r.s.stamp()
	d.kbs[kb.ID] = kb
	return nil
}

func (r *Repository) DeleteDocument(_ context.Context, tc domain.TenantContext, id domain.ID, dryRun bool) (domain.DeletionReport, []string, error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	doc, err := r.document(tc, id)
	if err != nil {
		return domain.DeletionReport{}, nil, err
	}
	d := r.s.tenant(tc.TenantID)
	var versions []domain.ID
	keys := []string{}
	for vid, v := range d.versions {
		if v.DocumentID == id {
			versions = append(versions, vid)
			keys = append(keys, v.StorageKey)
		}
	}
	var chunkIDs []domain.ID
	for cid, c := range d.chunks {
		if c.DocumentID == id {
			chunkIDs = append(chunkIDs, cid)
		}
	}
	embeddings := 0
	for _, vectors := range d.vectors {
		for _, cid := range chunkIDs {
			if _, ok := vectors[cid]; ok {
				embeddings++
			}
		}
	}
	sort.Strings(keys)
	report := domain.DeletionReport{
		DocumentID: id, Versions: len(versions), Chunks: len(chunkIDs), Embeddings: embeddings,
		StoredObjects: len(keys), Executed: !dryRun,
	}
	if !dryRun {
		for _, cid := range chunkIDs {
			delete(d.chunks, cid)
			delete(d.published, cid)
			for _, vectors := range d.vectors {
				delete(vectors, cid)
			}
		}
		for _, vid := range versions {
			delete(d.versions, vid)
		}
		delete(d.documents, id)
		kb := d.kbs[doc.KnowledgeBaseID]
		kb.Epoch++
		kb.UpdatedAt = r.s.stamp()
		d.kbs[kb.ID] = kb
	}
	return report, keys, nil
}
