package postgres

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// The integration test runs against a real PostgreSQL with pgvector. Set
// DOCMIND_TEST_DATABASE_URL to a superuser URL, for example
// postgres://postgres:test@127.0.0.1:55432/postgres?sslmode=disable. The test creates a fresh
// database, migrates it as the owner and then connects as the application role, so row-level
// security is enforced.

const testAppRole = "docmind_it_app"

type env struct {
	db      *DB
	repo    *Repository
	vectors *VectorIndex
	lexical *LexicalIndex
	jobs    *JobQueue
	audit   *AuditLog
	dir     *TenantDirectory
}

func setup(t *testing.T) *env {
	t.Helper()
	superURL := os.Getenv("DOCMIND_TEST_DATABASE_URL")
	if superURL == "" {
		t.Skip("DOCMIND_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	name := fmt.Sprintf("docmind_it_%d", time.Now().UnixNano())
	admin, err := pgx.Connect(ctx, superURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(context.Background())
	})

	owner, err := url.Parse(superURL)
	if err != nil {
		t.Fatal(err)
	}
	owner.Path = "/" + name
	app := *owner
	app.User = url.UserPassword(testAppRole, "apppw")

	applied, err := Migrate(ctx, owner.String(), app.String())
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(applied) != 1 || applied[0] != "0001_initial.sql" {
		t.Fatalf("applied = %v", applied)
	}
	again, err := Migrate(ctx, owner.String(), app.String())
	if err != nil || len(again) != 0 {
		t.Fatalf("second migrate = %v, %v", again, err)
	}
	if v, err := CurrentVersion(ctx, owner.String()); err != nil || v != 1 {
		t.Fatalf("current version = %d, %v", v, err)
	}

	db, err := Connect(ctx, app.String(), 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	dir, err := NewTenantDirectory(db, "test-pepper")
	if err != nil {
		t.Fatal(err)
	}
	return &env{db: db, repo: NewRepository(db), vectors: NewVectorIndex(db), lexical: NewLexicalIndex(db),
		jobs: NewJobQueue(db), audit: NewAuditLog(db), dir: dir}
}

// must returns v and panics on err: Go cannot pass a multi-value call next to t, and a
// panic fails the test with the stack of the failing call.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func wantCode(t *testing.T, err error, code domain.Code) {
	t.Helper()
	if !domain.HasCode(err, code) {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func ids(hits []domain.ChunkHit) []domain.ID {
	out := make([]domain.ID, len(hits))
	for i, h := range hits {
		out[i] = h.ChunkID
	}
	return out
}

func TestNewTenantDirectoryRequiresPepper(t *testing.T) {
	if _, err := NewTenantDirectory(nil, ""); err == nil {
		t.Fatal("expected an error")
	}
}

func TestIntegration(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	// ------------------------------------------------------------ tenants and keys
	tenantA := must(e.dir.CreateTenant(ctx, "acme", "Acme"))
	tenantB := must(e.dir.CreateTenant(ctx, "globex", "Globex"))
	_, err := e.dir.CreateTenant(ctx, "acme", "Again")
	wantCode(t, err, domain.CodeConflict)
	if got := must(e.dir.GetTenant(ctx, "acme")); got.ID != tenantA.ID {
		t.Fatalf("GetTenant = %v", got)
	}
	_, err = e.dir.GetTenant(ctx, "missing")
	wantCode(t, err, domain.CodeNotFound)

	limit := int64(10)
	if err := e.dir.SetQuotas(ctx, tenantA.ID, domain.TenantQuotas{Documents: &limit}); err != nil {
		t.Fatal(err)
	}
	if q := must(e.dir.GetQuotas(ctx, tenantA.ID)); q.Documents == nil || *q.Documents != 10 || q.Bytes != nil {
		t.Fatalf("quotas = %+v", q)
	}

	issued := must(e.dir.IssueAPIKey(ctx, tenantA.ID, "bot", []domain.Role{domain.RoleWriter, domain.RoleReader}))
	tcA := must(e.dir.Authenticate(ctx, issued.Key, domain.InterfaceAPI))
	if tcA.TenantID != tenantA.ID || tcA.PrincipalID != issued.PrincipalID || !tcA.Has(domain.RoleWriter) {
		t.Fatalf("authenticated context = %+v", tcA)
	}
	_, err = e.dir.Authenticate(ctx, issued.Key+"x", domain.InterfaceAPI)
	wantCode(t, err, domain.CodeUnauthenticated)
	keys := must(e.dir.ListAPIKeys(ctx, tenantA.ID))
	if len(keys) != 1 || keys[0].KeyPrefix != issued.KeyPrefix || keys[0].PrincipalName != "bot" {
		t.Fatalf("keys = %+v", keys)
	}
	wantCode(t, e.dir.RevokeAPIKey(ctx, tenantB.ID, issued.KeyPrefix), domain.CodeNotFound)

	tcA = adminCtx(tenantA.ID)
	tcB := adminCtx(tenantB.ID)

	// ------------------------------------------------------------ knowledge base
	cfg := domain.DefaultKnowledgeBaseConfig()
	cfg.Embeddings.Dimension = 3
	kb := must(e.repo.CreateKnowledgeBase(ctx, tcA, "laws", "Laws", cfg))
	_, err = e.repo.CreateKnowledgeBase(ctx, tcA, "laws", "Laws", cfg)
	wantCode(t, err, domain.CodeConflict)
	if got := must(e.repo.GetKnowledgeBase(ctx, tcA, "laws")); got.ID != kb.ID || got.Config.Embeddings.Dimension != 3 {
		t.Fatalf("GetKnowledgeBase = %+v", got)
	}
	space := must(e.repo.GetEmbeddingSpace(ctx, tcA, kb.ActiveEmbeddingSpaceID))
	if space.Dimension != 3 || space.Distance != domain.DistanceCosine {
		t.Fatalf("space = %+v", space)
	}
	if err := e.vectors.EnsureSpace(ctx, tcA, space); err != nil {
		t.Fatal(err)
	}
	if err := e.vectors.EnsureSpace(ctx, tcA, space); err != nil {
		t.Fatalf("second EnsureSpace: %v", err)
	}

	// ------------------------------------------------------------ document, version, chunks
	ext := "doc-1"
	doc := must(e.repo.UpsertDocument(ctx, tcA, ports.UpsertDocumentInput{KnowledgeBaseID: kb.ID, Title: "CDC",
		MimeType: domain.MimeText, SourceType: "upload", ExternalID: &ext, Metadata: domain.Metadata{"tag": "x"}}))
	same := must(e.repo.UpsertDocument(ctx, tcA, ports.UpsertDocumentInput{KnowledgeBaseID: kb.ID, Title: "CDC",
		MimeType: domain.MimeText, SourceType: "upload", ExternalID: &ext, Metadata: domain.Metadata{"tag": "x"}}))
	if same.ID != doc.ID {
		t.Fatal("upsert with the same external id created a new document")
	}
	if found := must(e.repo.FindDocument(ctx, tcA, kb.ID, ext)); found == nil || found.ID != doc.ID {
		t.Fatalf("FindDocument = %v", found)
	}
	v1 := must(e.repo.CreateVersion(ctx, tcA, ports.CreateVersionInput{DocumentID: doc.ID, ContentHash: "h1", StorageKey: "k/1", SizeBytes: 100}))
	if v1.Version != 1 || v1.Status != domain.VersionIndexing {
		t.Fatalf("v1 = %+v", v1)
	}
	section := "Art. 27"
	chunks := must(e.repo.SaveChunks(ctx, tcA, v1, []domain.ChunkDraft{
		{Ordinal: 0, Text: "A ação do consumidor prescreve em cinco anos.", TokenCount: 9, EndOffset: 45, Section: &section},
		{Ordinal: 1, Text: "Outro trecho sobre garantia.", TokenCount: 5, StartOffset: 46, EndOffset: 74, Metadata: domain.Metadata{"extra": 1}},
	}, "pt"))
	if len(chunks) != 2 || chunks[0].Metadata["tag"] != "x" || chunks[1].Metadata["extra"] == nil || chunks[0].DocumentTitle != "CDC" {
		t.Fatalf("chunks = %+v", chunks)
	}
	if err := e.vectors.Upsert(ctx, tcA, space, kb.ID, []ports.VectorItem{
		{ChunkID: chunks[0].ID, Vector: []float32{1, 0, 0}},
		{ChunkID: chunks[1].ID, Vector: []float32{0, 1, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	if n := must(e.vectors.Count(ctx, tcA, space, []domain.ID{chunks[0].ID, chunks[1].ID})); n != 2 {
		t.Fatalf("count = %d", n)
	}
	if hits := must(e.lexical.Search(ctx, tcA, kb.ID, "acao", 10, nil, "pt")); len(hits) != 0 {
		t.Fatalf("unpublished chunks are visible: %v", hits)
	}

	if err := e.repo.PublishVersion(ctx, tcA, v1.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(e.repo.GetKnowledgeBaseByID(ctx, tcA, kb.ID)); got.Epoch != kb.Epoch+1 {
		t.Fatalf("epoch = %d, want %d", got.Epoch, kb.Epoch+1)
	}

	lex := must(e.lexical.Search(ctx, tcA, kb.ID, "acao prescrição", 10, nil, "pt"))
	if len(lex) != 1 || lex[0].ChunkID != chunks[0].ID || lex[0].Score <= 0 {
		t.Fatalf("lexical hits = %v", lex)
	}
	if e.lexical.Name() != "tsvector" {
		t.Fatal("lexical name")
	}
	dense := must(e.vectors.Search(ctx, tcA, space, kb.ID, []float32{0.9, 0.1, 0}, 2, nil, 40))
	if len(dense) != 2 || dense[0].ChunkID != chunks[0].ID || dense[0].Score < dense[1].Score {
		t.Fatalf("dense hits = %v", dense)
	}
	_, err = e.vectors.Search(ctx, tcA, space, kb.ID, []float32{1, 0}, 2, nil, 40)
	wantCode(t, err, domain.CodeInvalidArgument)

	filters := map[string]struct {
		f    *domain.Filter
		want int
	}{
		"eq":       {&domain.Filter{Op: domain.FilterEq, Key: "tag", Value: "x"}, 2},
		"in":       {&domain.Filter{Op: domain.FilterIn, Key: "extra", Values: []any{1, 2}}, 1},
		"exists":   {&domain.Filter{Op: domain.FilterExists, Key: "extra"}, 1},
		"no match": {&domain.Filter{Op: domain.FilterEq, Key: "tag", Value: "y"}, 0},
	}
	for name, c := range filters {
		hits := must(e.vectors.Search(ctx, tcA, space, kb.ID, []float32{1, 1, 0}, 10, c.f, 40))
		if len(hits) != c.want {
			t.Errorf("vector filter %s: %d hits, want %d", name, len(hits), c.want)
		}
		lexHits := must(e.lexical.Search(ctx, tcA, kb.ID, "ação garantia", 10, c.f, "pt"))
		if len(lexHits) != c.want {
			t.Errorf("lexical filter %s: %d hits, want %d", name, len(lexHits), c.want)
		}
	}

	got := must(e.repo.GetChunks(ctx, tcA, []domain.ID{chunks[1].ID, domain.NewID(), chunks[0].ID}))
	if len(got) != 2 || got[0].ID != chunks[1].ID || got[1].ID != chunks[0].ID {
		t.Fatalf("GetChunks order = %v", got)
	}

	// ------------------------------------------------------------ second version
	v2 := must(e.repo.CreateVersion(ctx, tcA, ports.CreateVersionInput{DocumentID: doc.ID, ContentHash: "h2", StorageKey: "k/2", SizeBytes: 50}))
	if v2.Version != 2 {
		t.Fatalf("v2 = %+v", v2)
	}
	chunks2 := must(e.repo.SaveChunks(ctx, tcA, v2, []domain.ChunkDraft{{Ordinal: 0, Text: "Nova redação sobre garantia legal.", TokenCount: 5, EndOffset: 34}}, "pt"))
	if err := e.vectors.Upsert(ctx, tcA, space, kb.ID, []ports.VectorItem{{ChunkID: chunks2[0].ID, Vector: []float32{0, 0, 1}}}); err != nil {
		t.Fatal(err)
	}
	if err := e.repo.PublishVersion(ctx, tcA, v2.ID); err != nil {
		t.Fatal(err)
	}
	if old := must(e.repo.GetVersion(ctx, tcA, v1.ID)); old.Status != domain.VersionSuperseded {
		t.Fatalf("v1 status = %s", old.Status)
	}
	if cur := must(e.repo.GetCurrentVersion(ctx, tcA, doc.ID)); cur == nil || cur.ID != v2.ID {
		t.Fatalf("current version = %v", cur)
	}
	lex = must(e.lexical.Search(ctx, tcA, kb.ID, "garantia", 10, nil, "pt"))
	if len(lex) != 1 || lex[0].ChunkID != chunks2[0].ID {
		t.Fatalf("after v2, lexical hits = %v", lex)
	}
	dense = must(e.vectors.Search(ctx, tcA, space, kb.ID, []float32{1, 1, 1}, 10, nil, 40))
	if len(dense) != 1 || dense[0].ChunkID != chunks2[0].ID {
		t.Fatalf("after v2, dense hits = %v", dense)
	}

	// ------------------------------------------------------------ listing, rename, usage
	doc2 := must(e.repo.UpsertDocument(ctx, tcA, ports.UpsertDocumentInput{KnowledgeBaseID: kb.ID, Title: "Draft",
		MimeType: domain.MimeMarkdown, SourceType: "upload"}))
	listed := must(e.repo.ListDocuments(ctx, tcA, kb.ID, 10, 0))
	if len(listed) != 2 || listed[0].Document.ID != doc2.ID || listed[0].Version != nil ||
		listed[1].Version == nil || listed[1].Version.ID != v2.ID {
		t.Fatalf("listed = %+v", listed)
	}
	if page := must(e.repo.ListDocuments(ctx, tcA, kb.ID, 1, 1)); len(page) != 1 || page[0].Document.ID != doc.ID {
		t.Fatalf("second page = %+v", page)
	}
	renamed := must(e.repo.RenameDocument(ctx, tcA, doc.ID, "  Código do Consumidor  "))
	if renamed.Title != "Código do Consumidor" || !renamed.UpdatedAt.After(*doc.UpdatedAt) && !renamed.UpdatedAt.Equal(*doc.UpdatedAt) {
		t.Fatalf("renamed = %+v", renamed)
	}
	_, err = e.repo.RenameDocument(ctx, tcA, doc.ID, "   ")
	wantCode(t, err, domain.CodeInvalidArgument)
	if n := must(e.repo.CountDocuments(ctx, tcA, kb.ID)); n != 2 {
		t.Fatalf("CountDocuments = %d", n)
	}
	if u := must(e.repo.GetUsage(ctx, tcA)); u.Documents != 2 || u.Bytes != 50 {
		t.Fatalf("usage = %+v", u)
	}

	// ------------------------------------------------------------ jobs
	job := must(e.jobs.Enqueue(ctx, tcA, ports.EnqueueInput{Kind: domain.JobIngest, KnowledgeBaseID: &kb.ID, Input: map[string]any{"document_id": doc.ID.String()}}))
	if job.Status != domain.JobPending {
		t.Fatalf("job = %+v", job)
	}
	claimed := must(e.jobs.Claim(ctx, "w1", time.Minute))
	if claimed == nil || claimed.Job.ID != job.ID || claimed.Job.Attempt != 1 || claimed.TC.TenantID != tenantA.ID ||
		claimed.Job.InputString("document_id") != doc.ID.String() {
		t.Fatalf("claimed = %+v", claimed)
	}
	if next := must(e.jobs.Claim(ctx, "w2", time.Minute)); next != nil {
		t.Fatalf("claimed a second job: %+v", next)
	}
	if err := e.jobs.Heartbeat(ctx, job.ID, "w1", time.Minute); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := e.jobs.RecordStep(ctx, claimed.TC, job.ID, domain.IngestionStep{Name: "parse", Status: domain.JobSucceeded, Attempt: 1,
		DocumentID: &doc.ID, StartedAt: &now, FinishedAt: &now}); err != nil {
		t.Fatal(err)
	}
	if err := e.jobs.Fail(ctx, claimed.TC, job.ID, map[string]any{"message": "boom"}, true, 3); err != nil {
		t.Fatal(err)
	}
	if j := must(e.jobs.Get(ctx, tcA, job.ID)); j.Status != domain.JobPending || len(j.Steps) != 1 || j.Steps[0].Name != "parse" {
		t.Fatalf("after retryable failure = %+v", j)
	}
	claimed = must(e.jobs.Claim(ctx, "w1", time.Minute))
	if claimed == nil || claimed.Job.Attempt != 2 {
		t.Fatalf("second claim = %+v", claimed)
	}
	if err := e.jobs.Complete(ctx, claimed.TC, job.ID, map[string]any{"chunks": 1}); err != nil {
		t.Fatal(err)
	}
	if j := must(e.jobs.Get(ctx, tcA, job.ID)); j.Status != domain.JobSucceeded || j.FinishedAt == nil {
		t.Fatalf("completed job = %+v", j)
	}

	lost := must(e.jobs.Enqueue(ctx, tcA, ports.EnqueueInput{Kind: domain.JobReindex, KnowledgeBaseID: &kb.ID}))
	if c := must(e.jobs.Claim(ctx, "w3", time.Second)); c == nil || c.Job.ID != lost.ID {
		t.Fatalf("claim lost job = %+v", c)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := must(e.jobs.RequeueExpired(ctx, 3)); n != 1 {
		t.Fatalf("requeued = %d", n)
	}
	if j := must(e.jobs.Get(ctx, tcA, lost.ID)); j.Status != domain.JobPending {
		t.Fatalf("requeued job = %+v", j)
	}

	// ------------------------------------------------------------ audit
	if err := e.audit.Record(ctx, tcA, domain.AuditEvent{Interface: domain.InterfaceAPI, Action: "document.delete",
		Outcome: domain.OutcomeDenied, ResourceType: "document", ResourceID: doc.ID.String()}); err != nil {
		t.Fatal(err)
	}
	denied := must(e.audit.ListEvents(ctx, tcA, ports.AuditFilter{Outcome: domain.OutcomeDenied, Limit: 10}))
	if len(denied) != 1 || denied[0].Action != "document.delete" || denied[0].CreatedAt == nil || denied[0].TenantID != tenantA.ID {
		t.Fatalf("denied events = %+v", denied)
	}
	if issuedEvents := must(e.audit.ListEvents(ctx, tcA, ports.AuditFilter{Action: "api_key.issue", Limit: 10})); len(issuedEvents) != 1 {
		t.Fatalf("api_key.issue events = %+v", issuedEvents)
	}
	if err := e.audit.RecordQuery(ctx, tcA, domain.QueryLogEntry{Interface: domain.InterfaceAPI, Mode: "search",
		QueryHash: []byte{1, 2, 3}, ResultCount: 2, LatencyMS: 12, KnowledgeBaseID: &kb.ID}); err != nil {
		t.Fatal(err)
	}

	// ------------------------------------------------------------ isolation
	_, err = e.repo.GetKnowledgeBaseByID(ctx, tcB, kb.ID)
	wantCode(t, err, domain.CodeNotFound)
	_, err = e.repo.GetDocument(ctx, tcB, doc.ID)
	wantCode(t, err, domain.CodeNotFound)
	_, err = e.jobs.Get(ctx, tcB, job.ID)
	wantCode(t, err, domain.CodeNotFound)
	if kbs := must(e.repo.ListKnowledgeBases(ctx, tcB)); len(kbs) != 0 {
		t.Fatalf("tenant B sees knowledge bases: %v", kbs)
	}
	if docs := must(e.repo.ListDocuments(ctx, tcB, kb.ID, 10, 0)); len(docs) != 0 {
		t.Fatalf("tenant B sees documents: %v", docs)
	}
	if events := must(e.audit.ListEvents(ctx, tcB, ports.AuditFilter{Limit: 10})); len(events) != 0 {
		t.Fatalf("tenant B sees audit events: %v", events)
	}
	if hits := must(e.lexical.Search(ctx, tcB, kb.ID, "garantia", 10, nil, "pt")); len(hits) != 0 {
		t.Fatalf("tenant B lexical hits: %v", hits)
	}
	if n := must(e.vectors.Count(ctx, tcB, space, ids(dense))); n != 0 {
		t.Fatalf("tenant B vector count = %d", n)
	}

	// ------------------------------------------------------------ revoke and delete
	if err := e.dir.RevokeAPIKey(ctx, tenantA.ID, issued.KeyPrefix); err != nil {
		t.Fatal(err)
	}
	_, err = e.dir.Authenticate(ctx, issued.Key, domain.InterfaceAPI)
	wantCode(t, err, domain.CodeUnauthenticated)

	preview, previewKeys := must2(t)(e.repo.DeleteDocument(ctx, tcA, doc.ID, true))
	if preview.Executed || preview.Versions != 2 || preview.Chunks != 3 || preview.Embeddings != 3 || len(previewKeys) != 2 {
		t.Fatalf("preview = %+v, keys %v", preview, previewKeys)
	}
	if _, err := e.repo.GetDocument(ctx, tcA, doc.ID); err != nil {
		t.Fatalf("dry run deleted the document: %v", err)
	}
	report, keysDeleted := must2(t)(e.repo.DeleteDocument(ctx, tcA, doc.ID, false))
	if !report.Executed || len(keysDeleted) != 2 {
		t.Fatalf("report = %+v, keys %v", report, keysDeleted)
	}
	_, err = e.repo.GetDocument(ctx, tcA, doc.ID)
	wantCode(t, err, domain.CodeNotFound)
	if hits := must(e.lexical.Search(ctx, tcA, kb.ID, "garantia", 10, nil, "pt")); len(hits) != 0 {
		t.Fatalf("deleted chunks are still searchable: %v", hits)
	}
	_, _, err = e.repo.DeleteDocument(ctx, tcB, doc2.ID, false)
	wantCode(t, err, domain.CodeNotFound)
}

func must2(t *testing.T) func(domain.DeletionReport, []string, error) (domain.DeletionReport, []string) {
	return func(r domain.DeletionReport, keys []string, err error) (domain.DeletionReport, []string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return r, keys
	}
}
