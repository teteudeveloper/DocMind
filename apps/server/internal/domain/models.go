package domain

import "time"

// Metadata is a JSON object attached to documents and chunks.
type Metadata = map[string]any

type Distance string

const (
	DistanceCosine Distance = "cosine"
	DistanceDot    Distance = "dot"
	DistanceL2     Distance = "l2"
)

type SpaceStatus string

const (
	SpaceBuilding SpaceStatus = "building"
	SpaceActive   SpaceStatus = "active"
	SpaceRetired  SpaceStatus = "retired"
)

type VersionStatus string

const (
	VersionIndexing   VersionStatus = "indexing"
	VersionPublished  VersionStatus = "published"
	VersionSuperseded VersionStatus = "superseded"
	VersionFailed     VersionStatus = "failed"
)

type JobKind string

const (
	JobIngest     JobKind = "ingest"
	JobReindex    JobKind = "reindex"
	JobEvaluation JobKind = "evaluation"
	JobSync       JobKind = "sync"
)

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

// IsFinal reports whether the job will not change state again.
func (s JobStatus) IsFinal() bool {
	return s == JobSucceeded || s == JobFailed || s == JobCancelled
}

type Tenant struct {
	ID       ID
	Slug     string
	Name     string
	Settings map[string]any
}

type EmbeddingSpace struct {
	ID        ID
	TenantID  ID
	Provider  string
	Model     string
	Dimension int
	Version   int
	Distance  Distance
	Status    SpaceStatus
}

// SameVectorsAs reports whether vectors of both spaces are comparable.
func (s EmbeddingSpace) SameVectorsAs(o EmbeddingSpace) bool {
	return s.Provider == o.Provider && s.Model == o.Model && s.Dimension == o.Dimension && s.Distance == o.Distance
}

type KnowledgeBase struct {
	ID                     ID
	TenantID               ID
	Slug                   string
	Name                   string
	Config                 KnowledgeBaseConfig
	ActiveEmbeddingSpaceID ID
	Epoch                  int64
	UpdatedAt              *time.Time
}

func (k KnowledgeBase) Language() string { return k.Config.Language }

type Document struct {
	ID               ID
	TenantID         ID
	KnowledgeBaseID  ID
	Title            string
	MimeType         string
	SourceType       string
	ExternalID       *string
	SourceURI        *string
	CurrentVersionID *ID
	Metadata         Metadata
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
}

type DocumentVersion struct {
	ID          ID
	TenantID    ID
	DocumentID  ID
	Version     int
	ContentHash string
	StorageKey  string
	SizeBytes   int64
	Status      VersionStatus
}

// ChunkDraft is a chunk before it receives identifiers. Offsets index the normalized text in
// Unicode code points.
type ChunkDraft struct {
	Ordinal     int
	Text        string
	TokenCount  int
	StartOffset int
	EndOffset   int
	Page        *int
	Section     *string
	Metadata    Metadata
}

type Chunk struct {
	ID                ID
	TenantID          ID
	KnowledgeBaseID   ID
	DocumentID        ID
	DocumentVersionID ID
	Ordinal           int
	Text              string
	TokenCount        int
	StartOffset       int
	EndOffset         int
	Page              *int
	Section           *string
	Metadata          Metadata
	DocumentTitle     string
}

// ChunkHit is an index result before the chunk is loaded.
type ChunkHit struct {
	ChunkID ID
	Score   float64
}

// Retriever names used in ScoredChunk.Retriever.
const (
	RetrieverDense   = "dense"
	RetrieverLexical = "lexical"
	RetrieverFuzzy   = "fuzzy"
	RetrieverBM25    = "bm25"
	RetrieverFusion  = "fusion"
	RetrieverRerank  = "rerank"
)

type ScoredChunk struct {
	Chunk     Chunk
	Score     float64
	Rank      int // starts at 1
	Retriever string
}

type IngestionStep struct {
	Name       string
	Status     JobStatus
	Attempt    int
	DocumentID *ID
	Error      map[string]any
	StartedAt  *time.Time
	FinishedAt *time.Time
}

type IngestionJob struct {
	ID              ID
	TenantID        ID
	Kind            JobKind
	Status          JobStatus
	Input           map[string]any
	KnowledgeBaseID *ID
	RequestedBy     *ID
	Result          map[string]any
	Error           map[string]any
	Attempt         int
	Steps           []IngestionStep
	CreatedAt       *time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
}

// InputString reads a string field of the job input.
func (j IngestionJob) InputString(key string) string {
	if v, ok := j.Input[key].(string); ok {
		return v
	}
	return ""
}

type DeletionReport struct {
	DocumentID    ID
	Versions      int
	Chunks        int
	Embeddings    int
	StoredObjects int
	Executed      bool
}

// KnowledgeBaseDeletionReport says what deleting a knowledge base removes, or would remove.
type KnowledgeBaseDeletionReport struct {
	KnowledgeBaseID ID
	Documents       int
	Versions        int
	Chunks          int
	Embeddings      int
	Executed        bool
}

// Audit outcomes.
const (
	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
	OutcomeError   = "error"
	OutcomePreview = "preview"
)

type AuditEvent struct {
	TenantID     ID
	Interface    Interface
	Action       string
	Outcome      string
	PrincipalID  *ID
	ResourceType string
	ResourceID   string
	Details      map[string]any
	TraceID      string
	CreatedAt    *time.Time // set by the audit log when it stores the event
}

// QueryLogEntry records one search or query. It stores the hash of the query text by default.
type QueryLogEntry struct {
	Interface       Interface
	Mode            string // search, query
	QueryHash       []byte
	ResultCount     int
	LatencyMS       int
	KnowledgeBaseID *ID
	PrincipalID     *ID
	QueryText       *string
	Grounded        *bool
	TraceID         string
}

// Ptr returns a pointer to v. Handy for optional fields.
func Ptr[T any](v T) *T { return &v }
