package memory

import (
	"docmind/server/internal/ports"
)

// Repository implements ports.KnowledgeRepository.
type Repository struct{ s *Store }

var _ ports.KnowledgeRepository = (*Repository)(nil)
