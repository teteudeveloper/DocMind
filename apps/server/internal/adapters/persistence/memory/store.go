// Package memory holds in-process adapters for tests, demos and single-process use.
//
// Every adapter shares one Store. Data is partitioned by tenant, so an id of another tenant is
// simply not found. The Store is safe for concurrent use; nothing survives a restart.
package memory

import (
	"sync"
	"time"

	"docmind/server/internal/domain"
)

type tenantData struct {
	kbs       map[domain.ID]domain.KnowledgeBase
	spaces    map[domain.ID]domain.EmbeddingSpace
	documents map[domain.ID]domain.Document
	versions  map[domain.ID]domain.DocumentVersion
	chunks    map[domain.ID]domain.Chunk
	published map[domain.ID]bool
	vectors   map[domain.ID]map[domain.ID][]float32 // space -> chunk -> vector
	jobs      map[domain.ID]domain.IngestionJob
	audit     []domain.AuditEvent
	queries   []domain.QueryLogEntry
	objects   map[string][]byte
	cache     map[string]cacheEntry
}

type cacheEntry struct {
	value   []byte
	expires time.Time
}

type keyRecord struct {
	tenantID      domain.ID
	principalID   domain.ID
	principalName string
	keyHash       []byte
	roles         []domain.Role
	revoked       bool
}

type jobLease struct {
	workerID string
	until    time.Time
}

// Store is the shared state of the memory adapters.
type Store struct {
	mu      sync.Mutex
	pepper  string
	tenants map[domain.ID]domain.Tenant
	keys    map[string]*keyRecord
	leases  map[domain.ID]*jobLease
	data    map[domain.ID]*tenantData
	now     func() time.Time
}

// NewStore returns an empty store. pepper keys the API key hashes ("" uses a fixed test pepper).
func NewStore(pepper string) *Store {
	if pepper == "" {
		pepper = "memory-pepper"
	}
	return &Store{
		pepper: pepper, tenants: map[domain.ID]domain.Tenant{}, keys: map[string]*keyRecord{},
		leases: map[domain.ID]*jobLease{}, data: map[domain.ID]*tenantData{},
		now: func() time.Time { return time.Now().UTC() },
	}
}

// tenant returns the data of a tenant. The caller holds s.mu.
func (s *Store) tenant(id domain.ID) *tenantData {
	d, ok := s.data[id]
	if !ok {
		d = &tenantData{
			kbs: map[domain.ID]domain.KnowledgeBase{}, spaces: map[domain.ID]domain.EmbeddingSpace{},
			documents: map[domain.ID]domain.Document{}, versions: map[domain.ID]domain.DocumentVersion{},
			chunks: map[domain.ID]domain.Chunk{}, published: map[domain.ID]bool{},
			vectors: map[domain.ID]map[domain.ID][]float32{}, jobs: map[domain.ID]domain.IngestionJob{},
			objects: map[string][]byte{}, cache: map[string]cacheEntry{},
		}
		s.data[id] = d
	}
	return d
}

func (s *Store) stamp() *time.Time {
	t := s.now()
	return &t
}

// Adapters groups every memory adapter over one store.
type Adapters struct {
	Store         *Store
	Repository    *Repository
	VectorIndex   *VectorIndex
	LexicalIndex  *LexicalIndex
	ObjectStorage *ObjectStorage
	Cache         *Cache
	RateLimiter   *RateLimiter
	JobQueue      *JobQueue
	AuditLog      *AuditLog
	Tenants       *TenantDirectory
}

// New builds all memory adapters over a new store.
func New(pepper string) *Adapters {
	s := NewStore(pepper)
	return &Adapters{
		Store: s, Repository: &Repository{s}, VectorIndex: &VectorIndex{s}, LexicalIndex: &LexicalIndex{s},
		ObjectStorage: &ObjectStorage{s}, Cache: &Cache{s}, RateLimiter: NewRateLimiter(nil),
		JobQueue: &JobQueue{s}, AuditLog: &AuditLog{s}, Tenants: &TenantDirectory{s},
	}
}

func cloneMeta(m domain.Metadata) domain.Metadata {
	out := make(domain.Metadata, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
