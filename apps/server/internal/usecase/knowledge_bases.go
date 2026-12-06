package usecase

import (
	"context"
	"regexp"
	"strings"

	"docmind/server/internal/domain"
)

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidSlug reports whether s is a valid knowledge base slug.
func ValidSlug(s string) bool { return slugRE.MatchString(s) }

// KnowledgeBaseSummary is a base and its document count.
type KnowledgeBaseSummary struct {
	KnowledgeBase domain.KnowledgeBase
	DocumentCount int
}

// KnowledgeBases are the use cases of knowledge bases.
type KnowledgeBases struct{ deps *Deps }

// Create creates a base. cfg may be partial: it is merged over the server default configuration.
func (u *KnowledgeBases) Create(ctx context.Context, tc domain.TenantContext, slug, name string, cfg map[string]any) (domain.KnowledgeBase, error) {
	if err := tc.Require(domain.RoleAdmin); err != nil {
		return domain.KnowledgeBase{}, err
	}
	if !ValidSlug(slug) {
		return domain.KnowledgeBase{}, domain.InvalidArgument("The slug must have 1 to 63 characters: lowercase letters, digits and hyphens.")
	}
	name, err := validName(name)
	if err != nil {
		return domain.KnowledgeBase{}, err
	}
	resolved, err := u.ResolveConfig(cfg)
	if err != nil {
		return domain.KnowledgeBase{}, err
	}
	kb, err := u.deps.Repository.CreateKnowledgeBase(ctx, tc, slug, name, resolved)
	if err != nil {
		return domain.KnowledgeBase{}, err
	}
	space, err := u.deps.Repository.GetEmbeddingSpace(ctx, tc, kb.ActiveEmbeddingSpaceID)
	if err != nil {
		return domain.KnowledgeBase{}, err
	}
	if err := u.deps.VectorIndex.EnsureSpace(ctx, tc, space); err != nil {
		return domain.KnowledgeBase{}, err
	}
	_ = u.deps.audit(ctx, tc, "knowledge_base.create", domain.OutcomeSuccess, "knowledge_base", kb.ID.String(), map[string]any{"slug": slug})
	return kb, nil
}

// ResolveConfig merges a partial configuration over the server default and validates it.
func (u *KnowledgeBases) ResolveConfig(cfg map[string]any) (domain.KnowledgeBaseConfig, error) {
	return domain.ResolveKnowledgeBaseConfig(u.deps.DefaultConfig, cfg)
}

// List returns the bases of the tenant with their document counts.
func (u *KnowledgeBases) List(ctx context.Context, tc domain.TenantContext) ([]KnowledgeBaseSummary, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return nil, err
	}
	kbs, err := u.deps.Repository.ListKnowledgeBases(ctx, tc)
	if err != nil {
		return nil, err
	}
	out := make([]KnowledgeBaseSummary, 0, len(kbs))
	for _, kb := range kbs {
		n, err := u.deps.Repository.CountDocuments(ctx, tc, kb.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, KnowledgeBaseSummary{kb, n})
	}
	return out, nil
}

// Get returns one base by slug.
func (u *KnowledgeBases) Get(ctx context.Context, tc domain.TenantContext, slug string) (KnowledgeBaseSummary, error) {
	if err := tc.Require(domain.RoleReader); err != nil {
		return KnowledgeBaseSummary{}, err
	}
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, slug)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	n, err := u.deps.Repository.CountDocuments(ctx, tc, kb.ID)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	return KnowledgeBaseSummary{kb, n}, nil
}

// validName trims a display name and checks its length.
func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", domain.InvalidArgument("The name must not be empty.")
	}
	if len([]rune(name)) > 200 {
		return "", domain.InvalidArgument("The name must have at most 200 characters.")
	}
	return name, nil
}

// Rename changes the display name of a base. The slug, used in URLs and by clients, stays the same.
func (u *KnowledgeBases) Rename(ctx context.Context, tc domain.TenantContext, slug, name string) (KnowledgeBaseSummary, error) {
	if err := tc.Require(domain.RoleAdmin); err != nil {
		return KnowledgeBaseSummary{}, err
	}
	name, err := validName(name)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, slug)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	renamed, err := u.deps.Repository.RenameKnowledgeBase(ctx, tc, kb.ID, name)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	n, err := u.deps.Repository.CountDocuments(ctx, tc, kb.ID)
	if err != nil {
		return KnowledgeBaseSummary{}, err
	}
	_ = u.deps.audit(ctx, tc, "knowledge_base.rename", domain.OutcomeSuccess, "knowledge_base", kb.ID.String(),
		map[string]any{"slug": slug, "name": name})
	return KnowledgeBaseSummary{renamed, n}, nil
}

// Delete deletes a base and everything in it: documents, chunks, vectors, stored files and cached
// searches. Without confirm it only reports what would be deleted.
func (u *KnowledgeBases) Delete(ctx context.Context, tc domain.TenantContext, slug string, confirm bool) (domain.KnowledgeBaseDeletionReport, error) {
	if err := tc.Require(domain.RoleAdmin); err != nil {
		return domain.KnowledgeBaseDeletionReport{}, err
	}
	kb, err := u.deps.Repository.GetKnowledgeBase(ctx, tc, slug)
	if err != nil {
		return domain.KnowledgeBaseDeletionReport{}, err
	}
	report, err := u.deps.Repository.DeleteKnowledgeBase(ctx, tc, kb.ID, !confirm)
	if err != nil {
		return domain.KnowledgeBaseDeletionReport{}, err
	}
	outcome := domain.OutcomePreview
	if confirm {
		outcome = domain.OutcomeSuccess
		if _, err := u.deps.ObjectStorage.DeletePrefix(ctx, tc, KnowledgeBasePrefix(kb.ID)); err != nil {
			return domain.KnowledgeBaseDeletionReport{}, err
		}
		if u.deps.Cache != nil {
			u.deps.Cache.DeletePrefix(ctx, tc, "search:"+kb.ID.String()+":")
		}
		// The rows are already gone; a leftover index only costs disk space, so this is best effort.
		_ = u.deps.VectorIndex.DropSpace(ctx, tc, kb.ActiveEmbeddingSpaceID)
	}
	_ = u.deps.audit(ctx, tc, "knowledge_base.delete", outcome, "knowledge_base", kb.ID.String(), map[string]any{
		"slug": slug, "documents": report.Documents, "chunks": report.Chunks,
	})
	return report, nil
}
