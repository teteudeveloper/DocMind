# docmind-engine

Native text engine of DocMind, written in Rust and linked into the Go server through a C ABI.

*[Português abaixo](#português)*

## Scope

| Function | Purpose |
|---|---|
| `dm_normalize_text` | Unicode NFC, control/format character removal, whitespace collapsing, de-hyphenation across line breaks |
| `dm_token_spans` | Token boundaries in Unicode code points (runs of letters/digits, or single symbols) |
| `dm_split_text` | Structure-aware chunking: `tokens`, `recursive`, `sentence`, `markdown`, with overlap |
| `dm_content_hash` | SHA-256 of document content (hex) |
| `dm_simhash` | 64-bit SimHash over FNV-1a token hashes |
| `dm_rrf_fuse` | Reciprocal Rank Fusion with deterministic tie-breaking |
| `dm_free_*` | Releases buffers allocated by the library |

The ABI is declared in [`include/docmind_engine.h`](include/docmind_engine.h). Every call returns an error code; panics are caught at the FFI boundary and reported as code `99` instead of unwinding into Go.

## Specification and equivalence

The pure-Go implementation in [`apps/server/internal/engine/reference.go`](../../apps/server/internal/engine/reference.go) is the specification. This crate must produce identical output. `equivalence_native_test.go` checks it on fixed Unicode corpora and on 300 randomized texts (fixed seed) across every chunking strategy and parameter set, plus hashing and fusion.

## Build and test

```bash
cargo test --locked
cargo build --release                       # target/release/libdocmind_engine.a
cd apps/server && CGO_ENABLED=1 go test -tags native ./internal/engine/
```

From the repository root, `make engine` and `make test-native` do the same inside Docker.

The server uses this library when built with `-tags native` and `CGO_ENABLED=1` (the default production image). Without the tag it falls back to the Go reference; results are the same.

---

## Português

Motor nativo de texto do DocMind, em Rust, ligado ao servidor Go por uma ABI C.

- **O que faz:** normalização Unicode, spans de tokens, chunking orientado à estrutura com sobreposição, hash SHA-256, SimHash de 64 bits e fusão RRF. A ABI está em [`include/docmind_engine.h`](include/docmind_engine.h); panics são capturados na fronteira FFI e viram o código `99`.
- **Especificação:** a implementação em Go puro de [`apps/server/internal/engine/reference.go`](../../apps/server/internal/engine/reference.go). O teste `equivalence_native_test.go` compara as duas em textos fixos e em 300 textos aleatórios.
- **Compilar e testar:** `cargo test --locked`, `cargo build --release` e `CGO_ENABLED=1 go test -tags native ./internal/engine/` em `apps/server`. Na raiz, `make engine` e `make test-native` fazem o mesmo via Docker.
- **Uso no servidor:** com `-tags native` e `CGO_ENABLED=1` (padrão da imagem de produção). Sem a tag, o servidor usa a referência em Go, com o mesmo resultado.

---

Part of [DocMind](https://github.com/teteudeveloper/DocMind) — by **teteudev** · [LinkedIn](https://www.linkedin.com/in/teteudev) · [teteu.dev](https://teteu.dev) · [GitHub](https://github.com/teteudeveloper)
