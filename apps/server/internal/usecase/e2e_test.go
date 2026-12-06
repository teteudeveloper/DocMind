package usecase_test

import (
	"context"
	"strings"
	"testing"

	"docmind/server/internal/domain"
	"docmind/server/internal/testkit"
	"docmind/server/internal/usecase"
	"docmind/server/internal/worker"
)

const manual = `# Manual de férias

Cada colaborador tem direito a trinta dias de férias por ano. O pedido deve ser feito com quarenta e cinco dias de antecedência.

## Reembolso de despesas

Despesas de viagem são reembolsadas em até dez dias úteis após a entrega dos comprovantes.
`

func ingest(t *testing.T, e *testkit.Env, slug, name, text string) usecase.SubmitResult {
	t.Helper()
	ctx := context.Background()
	uc := e.Runtime.UseCases
	res, err := uc.Ingestion.Submit(ctx, e.TC, usecase.SubmitInput{
		KnowledgeBase: slug, Raw: domain.RawDocument{Filename: name, Data: []byte(text), SourceType: "upload"}, ExternalID: name,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.New(uc, nil, worker.Options{}).RunUntilIdle(ctx); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestIngestSearchQuery(t *testing.T) {
	e := testkit.New(t)
	ctx := context.Background()
	uc := e.Runtime.UseCases
	if _, err := uc.KnowledgeBases.Create(ctx, e.TC, "rh", "RH", nil); err != nil {
		t.Fatal(err)
	}
	res := ingest(t, e, "rh", "manual.md", manual)

	job, err := uc.Ingestion.Status(ctx, e.TC, res.Job.ID)
	if err != nil || job.Status != domain.JobSucceeded {
		t.Fatalf("job = %+v, err = %v", job, err)
	}
	if len(job.Steps) == 0 {
		t.Fatal("job has no steps")
	}

	found, err := uc.Search.Execute(ctx, e.TC, usecase.SearchInput{KnowledgeBase: "rh", Text: "reembolso de despesas de viagem", TopK: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Results) == 0 || !strings.Contains(found.Results[0].Chunk.Text, "reembolsadas") {
		t.Fatalf("top result does not mention the refund: %+v", found.Results)
	}

	ans, err := uc.Answer.Execute(ctx, e.TC, usecase.QueryInput{KnowledgeBase: "rh", Question: "Em quantos dias as despesas de viagem são reembolsadas?"})
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Grounded || len(ans.Citations) == 0 || !strings.Contains(ans.Text, "[1]") {
		t.Fatalf("answer = %+v", ans)
	}

	var deltas []string
	var final *domain.Answer
	err = uc.Answer.Stream(ctx, e.TC, usecase.QueryInput{KnowledgeBase: "rh", Question: "Quantos dias de férias por ano?"}, func(ev usecase.AnswerEvent) error {
		if ev.Final != nil {
			final = ev.Final
		} else {
			deltas = append(deltas, ev.Delta)
		}
		return nil
	})
	if err != nil || final == nil || len(deltas) == 0 {
		t.Fatalf("stream: err=%v final=%v deltas=%d", err, final, len(deltas))
	}

	list, err := uc.Documents.List(ctx, e.TC, "rh", 10, 0)
	if err != nil || len(list) != 1 || list[0].Version == nil || list[0].Version.Status != domain.VersionPublished {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	renamed, err := uc.Documents.Rename(ctx, e.TC, "rh", res.Document.ID, "Manual do colaborador")
	if err != nil || renamed.Title != "Manual do colaborador" {
		t.Fatalf("rename = %+v, err = %v", renamed, err)
	}

	// Same external id and content again: skipped, no new version.
	again, err := uc.Ingestion.Submit(ctx, e.TC, usecase.SubmitInput{KnowledgeBase: "rh", ExternalID: "manual.md", Raw: domain.RawDocument{Filename: "manual.md", Data: []byte(manual), SourceType: "upload"}})
	if err != nil || !again.Skipped {
		t.Fatalf("resubmit = %+v, err = %v", again, err)
	}

	preview, err := uc.Documents.Delete(ctx, e.TC, "rh", res.Document.ID, false)
	if err != nil || preview.Executed || preview.Chunks == 0 {
		t.Fatalf("preview = %+v, err = %v", preview, err)
	}
	done, err := uc.Documents.Delete(ctx, e.TC, "rh", res.Document.ID, true)
	if err != nil || !done.Executed {
		t.Fatalf("delete = %+v, err = %v", done, err)
	}
	after, err := uc.Search.Execute(ctx, e.TC, usecase.SearchInput{KnowledgeBase: "rh", Text: "reembolso", TopK: 3})
	if err != nil || len(after.Results) != 0 {
		t.Fatalf("search after delete = %+v, err = %v", after.Results, err)
	}
}

func TestNotFoundAnswerIsNotGrounded(t *testing.T) {
	e := testkit.New(t)
	ctx := context.Background()
	uc := e.Runtime.UseCases
	if _, err := uc.KnowledgeBases.Create(ctx, e.TC, "vazia", "Vazia", nil); err != nil {
		t.Fatal(err)
	}
	ans, err := uc.Answer.Execute(ctx, e.TC, usecase.QueryInput{KnowledgeBase: "vazia", Question: "Qual é a capital da França?"})
	if err != nil {
		t.Fatal(err)
	}
	if ans.Grounded || len(ans.Citations) != 0 {
		t.Fatalf("answer = %+v", ans)
	}
}

func TestTenantIsolationAndRoles(t *testing.T) {
	e := testkit.New(t)
	ctx := context.Background()
	uc := e.Runtime.UseCases
	if _, err := uc.KnowledgeBases.Create(ctx, e.TC, "rh", "RH", nil); err != nil {
		t.Fatal(err)
	}
	ingest(t, e, "rh", "manual.md", manual)

	_, _, other := e.AddTenant(t, "globex", domain.RoleAdmin)
	if _, err := uc.KnowledgeBases.Get(ctx, other, "rh"); !domain.HasKind(err, "NotFound") {
		t.Fatalf("other tenant sees the base: %v", err)
	}
	_, _, reader := e.AddTenant(t, "acme", domain.RoleReader)
	if _, err := uc.KnowledgeBases.Create(ctx, reader, "x", "X", nil); !domain.HasKind(err, "PermissionDenied") {
		t.Fatalf("reader created a base: %v", err)
	}
	if _, err := uc.Search.Execute(ctx, reader, usecase.SearchInput{KnowledgeBase: "rh", Text: "férias", TopK: 3}); err != nil {
		t.Fatalf("reader cannot search: %v", err)
	}
}

func TestQuotaDeniesUpload(t *testing.T) {
	e := testkit.New(t)
	ctx := context.Background()
	uc := e.Runtime.UseCases
	if _, err := uc.KnowledgeBases.Create(ctx, e.TC, "rh", "RH", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Runtime.Tenants.SetQuotas(ctx, e.Tenant.ID, domain.TenantQuotas{Bytes: domain.Ptr[int64](10)}); err != nil {
		t.Fatal(err)
	}
	_, err := uc.Ingestion.Submit(ctx, e.TC, usecase.SubmitInput{KnowledgeBase: "rh", Raw: domain.RawDocument{Filename: "manual.md", Data: []byte(manual), SourceType: "upload"}})
	if !domain.HasKind(err, "QuotaExceeded") {
		t.Fatalf("err = %v", err)
	}
}
