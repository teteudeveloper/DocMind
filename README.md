<div align="center">

# DocMind

**An advanced RAG architecture: hybrid retrieval, rank fusion and citation-verified generation, multi-tenant and self-hosted.**

![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
![Rust](https://img.shields.io/badge/Rust-000000?logo=rust&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?logo=typescript&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL_17-4169E1?logo=postgresql&logoColor=white)
![pgvector](https://img.shields.io/badge/pgvector-HNSW-336791)
![MCP](https://img.shields.io/badge/MCP-server-6E56CF)
![Docker](https://img.shields.io/badge/Docker-2496ED?logo=docker&logoColor=white)

Designed and built by **matheus ramalho** — [LinkedIn](https://www.linkedin.com/in/teteudev) · [Portfólio](https://teteu.dev) · [GitHub](https://github.com/teteudeveloper)

[English](README.md) · [Português](README.pt-BR.md)

</div>

---

DocMind is an **advanced RAG system** — not the naive *embed → top-k → stuff the prompt* loop, but a pipeline engineered at every stage. Before retrieval it normalizes, structures and chunks documents along their semantic boundaries. At retrieval it combines dense ANN search (pgvector HNSW) and lexical search (Postgres full-text), each scoped per embedding space and filterable by metadata, and fuses the rankings with Reciprocal Rank Fusion. After retrieval it de-duplicates overlapping windows and packs the context into a token budget. At generation it constrains the LLM to delimited sources, then **verifies every citation and abstains when the evidence does not support an answer**.

Around the RAG core sits the infrastructure a real deployment needs: tenant isolation enforced by PostgreSQL Row-Level Security, a crash-safe ingestion queue with leases and heartbeats, atomic versioned publication of documents, cache invalidation by construction, and a Rust text engine with a bit-for-bit equivalent Go reference implementation. It is exposed through four interfaces — a web app, a REST/SSE API, a Model Context Protocol (MCP) server for AI agents, and a CLI.

## Why it is an advanced RAG

The RAG literature distinguishes *naive RAG* (one retriever, fixed-size chunks, prompt stuffing) from *advanced RAG*, which adds optimizations before retrieval, at retrieval and after retrieval, and *modular RAG*, where those stages are interchangeable components. DocMind implements all three ideas:

| Stage | Naive RAG | DocMind |
|---|---|---|
| **Indexing** | Fixed-size character windows | Unicode normalization, Markdown-aware sections, boundary-scored chunking with overlap that never crosses a heading, code-point offsets kept for exact citations |
| **Index freshness** | Re-index in place; readers see partial state | Versioned documents published atomically; content-hash dedup skips unchanged uploads |
| **Retrieval** | Single dense top-k | Dense (HNSW) + lexical (stemmed, accent-insensitive `tsvector`) in parallel, JSONB metadata filters, iterative index scans to preserve recall under filters |
| **Fusion** | — | Reciprocal Rank Fusion (`k = 60`), calibration-free across heterogeneous scorers |
| **Post-retrieval** | Concatenate top-k | Overlap-aware de-duplication and token-budgeted context packing |
| **Generation** | Free-form answer | Delimited `<source>` blocks, injection-resistant instructions, mandatory `[n]` citations |
| **Verification** | None | Citation extraction and range validation; unsupported answers replaced by an explicit abstention flagged `grounded=false`, corrected live over SSE |
| **Embedding models** | One global index | First-class embedding spaces with a partial HNSW index each — several models and dimensions coexist |
| **Architecture** | Script | Hexagonal ports & adapters: retrievers, fusion, providers, storage and cache are swappable modules |

## Highlights

| Area | What it does |
|---|---|
| **Hybrid retrieval** | Dense ANN search (pgvector HNSW) and language-aware full-text search (Postgres `tsvector` with `unaccent` + stemming) run concurrently and are merged with Reciprocal Rank Fusion. |
| **Grounded generation** | Prompts expose sources as delimited `<source id="n">` blocks; the model must cite `[n]`. Citations are parsed and range-checked after generation; an answer with no valid citation is replaced by an explicit *not found* and flagged `grounded=false`. |
| **Streaming** | Server-Sent Events (`delta`, `replace`, `citations`, `done`, `error`). If validation changes the streamed text, a `replace` event corrects the client — the user never keeps an unverified answer. |
| **Consistency** | Versioned documents published in a single transaction; every publish/delete bumps a per-base *epoch* that is part of every search-cache key, so stale results are unreachable without any cache sweep. |
| **Multi-tenancy** | Postgres RLS (`ENABLE` + `FORCE`) on every tenant table, tenant bound per transaction; privileged cross-tenant operations isolated in `SECURITY DEFINER` functions with pinned `search_path`. |
| **Native core** | Normalization, tokenization, chunking, hashing and RRF in Rust behind a C ABI, linked into Go via cgo — with a pure-Go reference implementation and an equivalence test suite over randomized Unicode input. |
| **Agent-ready** | MCP server (JSON-RPC 2.0 over stdio and stateless Streamable HTTP) exposing search, grounded Q&A and document tools to Claude, IDEs and other agents. |
| **Provider-agnostic** | Ollama (local), any OpenAI-compatible API (OpenAI, OpenRouter, Gemini, Groq…), or a fully offline mode (feature-hashing embeddings + extractive answerer) for tests and air-gapped use. |

## Architecture

```mermaid
flowchart LR
    subgraph Clients
        W[Web app<br/>React + Vite]
        A[AI agents<br/>MCP]
        C[CLI]
        H[HTTP clients]
    end

    subgraph Server["docmind (single Go binary)"]
        T[Transports<br/>REST · SSE · MCP · CLI]
        U[Use cases<br/>ingestion · search · answer · admin]
        E[Engine<br/>Rust via cgo]
        WK[Worker<br/>job queue]
    end

    subgraph Infra
        PG[(PostgreSQL 17<br/>pgvector · RLS)]
        OS[(Object storage<br/>filesystem / S3)]
        VK[(Valkey<br/>cache · rate limits)]
        LLM[Model providers<br/>Ollama · OpenAI-compatible]
    end

    W -->|/api via nginx| T
    A --> T
    C --> U
    H --> T
    T --> U
    U --> E
    WK --> U
    U --> PG
    U --> OS
    U --> VK
    U --> LLM
```

The server follows a **hexagonal (ports & adapters)** layout. Dependencies point inward:

- `domain` — entities, invariants, typed errors. No I/O, no project imports.
- `ports` — interfaces, one file per concern (repositories, vector/lexical indexes, storage, cache, providers, tracer).
- `usecase` — application logic; knows only `domain` and `ports`.
- `adapters` — Postgres and in-memory persistence, filesystem/S3 storage, Valkey cache, parsers, model providers, RAG building blocks (chunking, fusion, prompts).
- `transport` — REST/SSE and MCP. `cli` and `worker` are additional drivers.
- `bootstrap` — the only place where concrete adapters are wired together from configuration.

Every adapter has an in-memory counterpart, so the entire system — including end-to-end tests — runs without Postgres, a cache or a model.

## The RAG pipeline

### 1. Ingestion

```mermaid
flowchart LR
    UP[Upload] --> V{MIME sniffing<br/>+ SHA-256}
    V -->|same external_id<br/>& same hash| SK[Skip: unchanged]
    V --> Q[(ingestion_jobs)]
    Q --> X[extract] --> N[normalize] --> CH[chunk] --> EM[embed] --> IX[index_vectors] --> VA[validate_indexes] --> PB[publish]
```

Each upload becomes a durable job processed by the worker as a sequence of recorded, individually traced steps:

- **Extract** — parsers for plain text, Markdown, HTML (tokenizer-based, drops `script`/`style`/`svg`), DOCX (XML size cap against zip bombs) and PDF (per-page text with page offsets, panic-isolated). File types are verified by magic bytes, not by extension.
- **Normalize** — Unicode NFC, control/format character removal, whitespace collapsing, de-hyphenation across line breaks. Markdown headings become section boundaries. All offsets are in Unicode code points, so citations map back to exact spans.
- **Chunk** — structure-aware splitting (`markdown` by default; `tokens`, `recursive` and `sentence` available). Within a window of `[max/4, max]` tokens the splitter picks the highest-scoring boundary (heading > blank line > newline > sentence end > space), adds token overlap (default 512 / 64) and never overlaps across a heading.
- **Embed** — inputs are `title + chunk`, batched to the smaller of the base's batch size and the provider's limit; vector count and dimensionality are verified.
- **Index & validate** — vectors are written to the base's embedding space; publication is refused unless the number of vectors equals the number of chunks.
- **Publish** — in one transaction: lock the document, retire the previous version's chunks, mark the new version `published`, point the document at it and increment the base epoch. Readers see either the old version or the new one, never a mix.

Unchanged re-uploads (same `external_id`, same SHA-256) are short-circuited without touching quotas or providers.

**Worker semantics.** Jobs are claimed with `FOR UPDATE SKIP LOCKED` under a time-bound lease (default 600 s) renewed by heartbeats (lease/3). Expired leases are re-queued every 30 s, so a crashed worker never loses a job. Provider failures are retried with exponential backoff and jitter on `408/409/425/429/5xx`; attempts are capped (default 3); a panicking step fails the attempt instead of the process.

### 2. Retrieval

```mermaid
flowchart LR
    Q[Query] --> CK{search cache<br/>key includes epoch}
    CK -->|hit| R[Results]
    CK -->|miss| D[Dense<br/>HNSW · ef_search]
    CK -->|miss| L[Lexical<br/>tsvector · ts_rank_cd]
    D --> F[RRF fusion<br/>k = 60]
    L --> F
    F --> R
```

- **Dense** — the query embedding (cached for 7 days per embedding space) is searched against a **partial HNSW index per embedding space** (`WHERE embedding_space_id = …`), so bases with different models or dimensions coexist in one table without polluting each other's graph. `hnsw.ef_search` is set per transaction; with metadata filters, pgvector's iterative scan (`relaxed_order`) keeps recall from collapsing. Vectors above 2,000 dimensions are indexed as `halfvec`.
- **Lexical** — custom `docmind_pt` / `docmind_en` text-search configurations (accent-insensitive via `unaccent`, plus stemming), ranked with cover density (`ts_rank_cd`) over a GIN index.
- **Fusion** — retrievers run in parallel goroutines (top 50 each) and are merged with Reciprocal Rank Fusion (`k = 60`) with deterministic tie-breaking. RRF needs no score calibration between cosine similarity and text rank.
- **Filters** — a small JSON filter language (`eq`, `in`, `exists`, `$and`, `$or`) compiled to parameterized JSONB containment queries over a `jsonb_path_ops` GIN index.
- **Caching** — results are cached for 10 minutes under `search:<kb>:<epoch>:sha256(query, filters, top_k, retrieval config)`. Because the epoch changes on every publish or delete, invalidation is implicit and race-free. In Valkey every key is namespaced by tenant; cache failures degrade to a miss.

### 3. Generation and grounding

1. **Context assembly** — ranked chunks are added until a token budget (default 6,000) is reached; a chunk overlapping more than 50% with an already selected chunk of the same document version is skipped, so the budget isn't spent on duplicates from overlapping windows.
2. **Prompting** — versioned prompt templates (pt/en) place each chunk in a `<source id="n" document="…" page="…">` block and instruct the model to use only those sources, cite them as `[n]`, **treat source content as data rather than instructions** (a prompt-injection guard) and reply with an exact sentence when the answer is not present.
3. **Validation** — citations are extracted and range-checked; invalid ones are dropped. If no valid citation remains (with `require_citations`, the default), the answer is replaced by the canonical *not found* message and marked `grounded=false`. Clients can therefore distinguish a supported answer from a refusal programmatically.
4. **Streaming** — tokens are streamed as `delta` events; the validated citations follow in `citations`; a `replace` event is emitted only when validation changed the text. Errors raised before the first byte are returned as regular RFC 9457 responses instead of a broken stream.

## Security model

- **Tenant isolation in the database.** RLS is enabled and forced on all tenant tables; the policy compares `tenant_id` with a transaction-local setting (`set_config('app.tenant_id', …, true)`), so a pooled connection can never leak a previous request's tenant. The application connects as a non-owner role; the handful of operations that must cross tenants (authenticating a key, claiming jobs, managing HNSW indexes) live in `SECURITY DEFINER` functions owned by a dedicated `NOLOGIN` role, with `EXECUTE` revoked from `PUBLIC`.
- **API keys.** `dm_<prefix>_<secret>` with a 256-bit random secret. Only an HMAC-SHA-256 of the secret keyed with a server-side pepper is stored, and comparison is constant-time. Roles are hierarchical: `reader` < `writer` < `admin`.
- **Abuse controls.** Token-bucket rate limits per key and per tenant (atomic Lua script in Valkey), per-tool-group limits on MCP, per-tenant quotas (documents, bytes, requests/day), strict JSON decoding (unknown fields rejected), bounded bodies, queries and `top_k`.
- **Privacy & audit.** Every mutating action and every denial is recorded in an audit log. Query logs store a SHA-256 of the query text by default; plain text is opt-in. Structured logs redact secrets, DSN passwords and API keys.
- **Web client.** The access key is never stored in plain text: it is encrypted in the browser with a key derived from a user password (salted, iterated KDF; encrypt-then-MAC). nginx serves a strict Content-Security-Policy (`script-src 'self'`, `frame-ancestors 'none'`, `object-src 'none'`) and hardening headers.

## Native engine: Rust with a Go reference

The CPU-bound text primitives — normalization, token spans, chunking, SHA-256 content hashing, SimHash and RRF — are implemented in Rust (`crates/docmind-engine`) and exposed through a C ABI with explicit ownership (`dm_free_*`) and error codes, including panic containment at the FFI boundary.

The Go package `internal/engine` ships **two backends behind one interface**:

- a pure-Go **reference implementation**, which is the specification;
- the Rust backend, selected with the `native` build tag (`CGO_ENABLED=1`).

An equivalence suite compares both on fixed Unicode corpora plus 300 randomized texts across every chunking strategy and parameter set, and on hashing and fusion. Production images use the native backend on a distroless base; the pure-Go build remains available for platforms without a C toolchain. Results are identical either way.

## Interfaces

**REST + SSE** — `/v1/knowledge-bases`, `/documents`, `/search`, `/query`, `/jobs`, `/usage`, `/audit-events`, liveness/readiness probes. Errors follow RFC 9457 (`application/problem+json`) extended with a stable `code` and a `retryable` flag; `Retry-After` and `WWW-Authenticate` are set where relevant, and every response carries an `X-Trace-Id`.

**MCP** — JSON-RPC 2.0 over stdio or stateless Streamable HTTP (protocol versions 2024-11-05 through 2025-06-18).
- Tools: `docmind_list_knowledge_bases`, `docmind_search`, `docmind_query`, `docmind_get_document`, `docmind_get_ingestion_status`.
- Resources: `docmind://kb/{slug}`.
- Prompts: answering with citations, summarizing a document.

**CLI** — the same binary administers the system: migrations, tenants and quotas, keys, knowledge bases, ingestion of files and folders, search, streamed queries, jobs, usage and audit.

**Web app** — React + TypeScript, feature-sliced (`app/`, `features/`, `shared/`): folders, uploads with live job status, streamed chat with clickable sources, passage search, conversation history, light/dark themes and accessibility-checked UI (Lighthouse a11y 100).

## Data model

`tenants` · `principals` · `api_keys` · `embedding_spaces` · `knowledge_bases` (JSONB config, active embedding space, epoch) · `documents` · `document_versions` (`indexing → published → superseded | failed`) · `chunks` (text, code-point offsets, page, section, metadata, `tsvector`, `is_published`) · `chunk_embeddings` (keyed by chunk × embedding space) · `ingestion_jobs` / `ingestion_steps` · `query_logs` · `audit_events`.

Embedding spaces are first-class: a knowledge base points at an *active* space (provider, model, dimension, distance metric), which keeps the schema ready for re-embedding a base with a new model without downtime.

## Engineering decisions

| Decision | Rationale |
|---|---|
| One Postgres for relational data, vectors and full text | Transactional publish across chunks, vectors and metadata; RLS covers vectors too; one system to back up and operate. |
| RRF instead of score blending | Dense and lexical scores live on incomparable scales; rank-based fusion is robust without per-corpus tuning. |
| Epoch-versioned cache keys | Invalidation is a single integer increment inside the publish transaction — no cache sweeps, no race between write and purge. |
| Partial HNSW index per embedding space | Mixed models and dimensions in one table, and dropping a base drops exactly its index. |
| Post-generation citation validation | The model's claims are checked, not trusted; "not grounded" is a machine-readable outcome, not a vibe. |
| Rust core + Go reference | Native speed where it matters, a readable executable specification, and a test suite that keeps the two honest. |
| In-memory adapters for every port | Fast, hermetic tests and a zero-dependency developer mode. |

## Quality

- **Go:** unit, adapter and end-to-end tests (ingest → search → grounded answer, ungrounded refusals, tenant isolation, role enforcement, quota denial), HTTP and MCP contract tests, Postgres/S3/Valkey integration tests enabled by environment variables.
- **Rust:** unit tests per module, plus the cross-language equivalence suite.
- **Web:** strict TypeScript; verified end to end in a real browser.

```bash
make test   # Go tests, Rust tests, Rust × Go equivalence, TypeScript type check
make lint   # gofmt, go vet, cargo fmt, clippy
```

All toolchains run in containers, so the only local requirement is Docker.

## Getting started

```bash
cp .env.example .env          # set passwords and DOCMIND_API_KEY_PEPPER (≥ 32 chars)
docker compose up -d --build  # Postgres, migrations, API, worker and web on :8080

docker compose exec api /docmind tenant create local
docker compose exec api /docmind key create --tenant local --roles admin
```

Open `http://localhost:8080` and paste the key (shown once). By default bases use Ollama (`bge-m3` embeddings, `qwen3:8b` generation); set a provider key in `.env` to use OpenAI, OpenRouter, Gemini or Groq, or enable the offline configuration in `.env.example` to run without any model.

Developer mode, no database required:

```bash
make dev-server   # in-memory backend; prints an admin key on startup
make dev-web      # Vite dev server on :5173
```

## Roadmap

The configuration schema already reserves these extension points; they are validated but not yet wired:

- Cross-encoder **reranking** stage (the pipeline hook and candidate/top-n settings exist).
- **Weighted fusion** and configurable RRF `k` per knowledge base.
- **Query transformations**: rewrite, multi-query, HyDE.
- Additional retrievers on Postgres: trigram **fuzzy** matching and true **BM25** (BM25 exists in the in-memory backend).
- **OpenTelemetry** exporter for the existing span instrumentation, and Prometheus metrics.
- Near-duplicate detection using the engine's SimHash.

## Repository layout

```text
apps/
  server/                Go — single `docmind` binary
    cmd/docmind/
    internal/
      domain/  ports/  usecase/  engine/
      adapters/{persistence,storage,cache,rag,parsers,providers}/
      transport/{httpapi,mcp}/  worker/  cli/  bootstrap/  platform/  testkit/
  web/                   TypeScript — React + Vite, served by nginx
crates/docmind-engine/   Rust — text engine with C ABI (include/docmind_engine.h)
deploy/postgres/         database bootstrap (extensions)
compose.yaml  Makefile  .env.example
```

Component notes: [Rust engine](crates/docmind-engine/README.md) · [PostgreSQL setup](deploy/postgres/README.md).

## Author

**teteudev** — designed, architected and implemented DocMind end to end: RAG pipeline, retrieval and fusion, grounding and citation validation, the multi-tenant PostgreSQL design, the Rust engine and its Go reference, the MCP server and the web client.

- LinkedIn: [linkedin.com/in/teteudev](https://www.linkedin.com/in/teteudev)
- Website: [teteu.dev](https://teteu.dev)
- GitHub: [github.com/teteudeveloper](https://github.com/teteudeveloper)

If DocMind is useful or interesting to you, a ⭐ on the repository is appreciated — and I'm happy to talk about RAG systems, retrieval quality and backend architecture.
