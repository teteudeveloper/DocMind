<div align="center">

# DocMind

**Uma arquitetura RAG avançada: recuperação híbrida, fusão de rankings e geração com citações verificadas, multi-tenant e self-hosted.**

![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
![Rust](https://img.shields.io/badge/Rust-000000?logo=rust&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?logo=typescript&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL_17-4169E1?logo=postgresql&logoColor=white)
![pgvector](https://img.shields.io/badge/pgvector-HNSW-336791)
![MCP](https://img.shields.io/badge/MCP-server-6E56CF)
![Docker](https://img.shields.io/badge/Docker-2496ED?logo=docker&logoColor=white)

Projetado e desenvolvido por **matheus ramalho** — [LinkedIn](https://www.linkedin.com/in/teteudev) · [Portfólio](https://teteu.dev) · [GitHub](https://github.com/teteudeveloper)

[English](README.md) · [Português](README.pt-BR.md)

</div>

---

O DocMind é um **sistema RAG avançado** — não o ciclo ingênuo *embedding → top-k → joga tudo no prompt*, mas uma pipeline projetada em cada etapa. Antes da recuperação, normaliza, estrutura e divide os documentos nas fronteiras semânticas. Na recuperação, combina busca vetorial ANN (pgvector HNSW) e busca léxica (full-text do Postgres), cada uma isolada por espaço de embeddings e filtrável por metadados, e funde os rankings com Reciprocal Rank Fusion. Depois da recuperação, elimina janelas sobrepostas e monta o contexto dentro de um orçamento de tokens. Na geração, restringe o LLM a fontes delimitadas e então **verifica cada citação e se abstém quando as evidências não sustentam a resposta**.

Em volta do núcleo RAG está a infraestrutura que um deploy real exige: isolamento de tenants garantido pela Row-Level Security do PostgreSQL, fila de ingestão resistente a falhas com leases e heartbeats, publicação atômica e versionada dos documentos, invalidação de cache por construção e um motor de texto em Rust com uma implementação de referência em Go equivalente bit a bit. Tudo exposto por quatro interfaces — aplicativo web, API REST/SSE, servidor Model Context Protocol (MCP) para agentes de IA e CLI.

## Por que é um RAG avançado

A literatura de RAG separa o *RAG ingênuo* (um único recuperador, chunks de tamanho fixo, prompt lotado) do *RAG avançado*, que adiciona otimizações antes, durante e depois da recuperação, e do *RAG modular*, em que essas etapas são componentes intercambiáveis. O DocMind implementa as três ideias:

| Etapa | RAG ingênuo | DocMind |
|---|---|---|
| **Indexação** | Janelas fixas de caracteres | Normalização Unicode, seções a partir do Markdown, chunking por pontuação de fronteiras com sobreposição que nunca atravessa um título, offsets em code points para citações exatas |
| **Atualização do índice** | Reindexa no lugar; leitores veem estado parcial | Documentos versionados e publicados atomicamente; dedup por hash do conteúdo ignora reenvios sem mudança |
| **Recuperação** | Top-k denso único | Densa (HNSW) + léxica (`tsvector` com stemming e sem acentos) em paralelo, filtros de metadados em JSONB, iterative scan do índice para manter o recall com filtros |
| **Fusão** | — | Reciprocal Rank Fusion (`k = 60`), sem calibração entre scores heterogêneos |
| **Pós-recuperação** | Concatena o top-k | Remoção de sobreposições e montagem do contexto por orçamento de tokens |
| **Geração** | Resposta livre | Blocos `<source>` delimitados, instruções resistentes a prompt injection, citações `[n]` obrigatórias |
| **Verificação** | Nenhuma | Extração e validação das citações; respostas sem sustentação viram uma abstenção explícita marcada `grounded=false`, corrigida ao vivo via SSE |
| **Modelos de embedding** | Um índice global | Espaços de embeddings como entidades próprias, cada um com seu índice HNSW parcial — vários modelos e dimensões convivem |
| **Arquitetura** | Script | Hexagonal (ports & adapters): recuperadores, fusão, provedores, armazenamento e cache são módulos substituíveis |

## Destaques

| Área | O que faz |
|---|---|
| **Recuperação híbrida** | Busca vetorial ANN (pgvector HNSW) e busca textual sensível ao idioma (`tsvector` do Postgres com `unaccent` + stemming) rodam em paralelo e são combinadas com Reciprocal Rank Fusion. |
| **Geração fundamentada** | O prompt expõe as fontes em blocos delimitados `<source id="n">` e o modelo precisa citar `[n]`. Depois da geração, as citações são extraídas e validadas; uma resposta sem citação válida é substituída por um *não encontrado* explícito e marcada `grounded=false`. |
| **Streaming** | Server-Sent Events (`delta`, `replace`, `citations`, `done`, `error`). Se a validação altera o texto transmitido, um evento `replace` corrige o cliente — o usuário nunca fica com uma resposta não verificada. |
| **Consistência** | Documentos versionados e publicados em uma única transação; cada publicação ou exclusão incrementa um *epoch* da base que faz parte de toda chave do cache de busca, então resultados antigos ficam inalcançáveis sem varrer o cache. |
| **Multi-tenancy** | RLS do Postgres (`ENABLE` + `FORCE`) em todas as tabelas de tenant, com o tenant fixado por transação; operações privilegiadas entre tenants isoladas em funções `SECURITY DEFINER` com `search_path` fixo. |
| **Núcleo nativo** | Normalização, tokenização, chunking, hashing e RRF em Rust atrás de uma ABI C, ligados ao Go via cgo — com uma implementação de referência em Go puro e uma suíte de equivalência sobre texto Unicode aleatório. |
| **Pronto para agentes** | Servidor MCP (JSON-RPC 2.0 via stdio e Streamable HTTP sem estado) que expõe busca, perguntas fundamentadas e documentos para o Claude, IDEs e outros agentes. |
| **Independente de provedor** | Ollama (local), qualquer API compatível com OpenAI (OpenAI, OpenRouter, Gemini, Groq…) ou um modo totalmente offline (embeddings por feature hashing + respostas extrativas) para testes e ambientes isolados. |

## Arquitetura

```mermaid
flowchart LR
    subgraph Clientes
        W[Aplicativo web<br/>React + Vite]
        A[Agentes de IA<br/>MCP]
        C[CLI]
        H[Clientes HTTP]
    end

    subgraph Servidor["docmind (binário Go único)"]
        T[Transportes<br/>REST · SSE · MCP · CLI]
        U[Casos de uso<br/>ingestão · busca · resposta · admin]
        E[Motor<br/>Rust via cgo]
        WK[Worker<br/>fila de jobs]
    end

    subgraph Infra
        PG[(PostgreSQL 17<br/>pgvector · RLS)]
        OS[(Armazenamento de objetos<br/>filesystem / S3)]
        VK[(Valkey<br/>cache · rate limit)]
        LLM[Provedores de modelo<br/>Ollama · compatíveis com OpenAI]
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

O servidor segue a **arquitetura hexagonal (ports & adapters)**. As dependências apontam para dentro:

- `domain` — entidades, invariantes e erros tipados. Sem I/O e sem importar nada do projeto.
- `ports` — interfaces, um arquivo por assunto (repositórios, índices vetorial e léxico, armazenamento, cache, provedores, tracer).
- `usecase` — lógica da aplicação; conhece apenas `domain` e `ports`.
- `adapters` — persistência Postgres e em memória, armazenamento filesystem/S3, cache Valkey, parsers, provedores de modelo e os blocos de RAG (chunking, fusão, prompts).
- `transport` — REST/SSE e MCP. `cli` e `worker` são outros pontos de entrada.
- `bootstrap` — único lugar onde os adaptadores concretos são ligados a partir da configuração.

Todo adaptador tem uma versão em memória, então o sistema inteiro — inclusive os testes ponta a ponta — roda sem Postgres, sem cache e sem modelo.

## A pipeline de RAG

### 1. Ingestão

```mermaid
flowchart LR
    UP[Upload] --> V{Detecção de MIME<br/>+ SHA-256}
    V -->|mesmo external_id<br/>e mesmo hash| SK[Ignorado: sem mudanças]
    V --> Q[(ingestion_jobs)]
    Q --> X[extract] --> N[normalize] --> CH[chunk] --> EM[embed] --> IX[index_vectors] --> VA[validate_indexes] --> PB[publish]
```

Cada upload vira um job durável, processado pelo worker como uma sequência de etapas registradas e rastreadas individualmente:

- **Extração** — parsers para texto puro, Markdown, HTML (baseado em tokenizer, descarta `script`/`style`/`svg`), DOCX (limite de tamanho do XML contra zip bombs) e PDF (texto por página com offsets, isolado contra panics). O tipo do arquivo é verificado pelos magic bytes, não pela extensão.
- **Normalização** — Unicode NFC, remoção de caracteres de controle e formatação, colapso de espaços, junção de palavras hifenizadas na quebra de linha. Títulos Markdown viram limites de seção. Todos os offsets são em code points Unicode, então as citações apontam para trechos exatos.
- **Chunking** — divisão orientada à estrutura (`markdown` por padrão; também `tokens`, `recursive` e `sentence`). Dentro de uma janela de `[max/4, max]` tokens, o divisor escolhe a fronteira de maior pontuação (título > linha em branco > quebra de linha > fim de frase > espaço), aplica sobreposição de tokens (padrão 512 / 64) e nunca sobrepõe através de um título.
- **Embeddings** — a entrada é `título + chunk`, em lotes do menor valor entre o tamanho de lote da base e o limite do provedor; a quantidade e a dimensão dos vetores são verificadas.
- **Indexação e validação** — os vetores são gravados no espaço de embeddings da base; a publicação é recusada se o número de vetores for diferente do número de chunks.
- **Publicação** — em uma transação: trava o documento, retira os chunks da versão anterior, marca a nova versão como `published`, aponta o documento para ela e incrementa o epoch da base. Quem lê vê a versão antiga ou a nova, nunca uma mistura.

Reenvios sem mudança (mesmo `external_id`, mesmo SHA-256) terminam na hora, sem consumir cota nem chamar provedores.

**Semântica do worker.** Os jobs são reivindicados com `FOR UPDATE SKIP LOCKED` sob um lease com prazo (padrão 600 s) renovado por heartbeats (lease/3). Leases vencidos voltam para a fila a cada 30 s, então um worker que cai nunca perde um job. Falhas de provedor são repetidas com backoff exponencial e jitter em `408/409/425/429/5xx`; as tentativas têm limite (padrão 3); um panic em uma etapa falha a tentativa, não o processo.

### 2. Recuperação

```mermaid
flowchart LR
    Q[Consulta] --> CK{cache de busca<br/>chave inclui o epoch}
    CK -->|acerto| R[Resultados]
    CK -->|falta| D[Densa<br/>HNSW · ef_search]
    CK -->|falta| L[Léxica<br/>tsvector · ts_rank_cd]
    D --> F[Fusão RRF<br/>k = 60]
    L --> F
    F --> R
```

- **Densa** — o embedding da consulta (em cache por 7 dias por espaço de embeddings) é buscado em um **índice HNSW parcial por espaço de embeddings** (`WHERE embedding_space_id = …`), então bases com modelos ou dimensões diferentes convivem na mesma tabela sem contaminar o grafo umas das outras. O `hnsw.ef_search` é definido por transação; com filtros de metadados, o iterative scan do pgvector (`relaxed_order`) evita a queda de recall. Vetores com mais de 2.000 dimensões são indexados como `halfvec`.
- **Léxica** — configurações de busca textual próprias `docmind_pt` / `docmind_en` (sem distinção de acentos via `unaccent`, mais stemming), ranqueadas por cover density (`ts_rank_cd`) sobre um índice GIN.
- **Fusão** — os recuperadores rodam em goroutines paralelas (top 50 cada) e são combinados com Reciprocal Rank Fusion (`k = 60`), com desempate determinístico. O RRF dispensa calibrar a similaridade de cosseno contra o rank textual.
- **Filtros** — uma pequena linguagem de filtros em JSON (`eq`, `in`, `exists`, `$and`, `$or`) compilada em consultas parametrizadas de containment JSONB sobre um índice GIN `jsonb_path_ops`.
- **Cache** — os resultados ficam 10 minutos em cache sob `search:<kb>:<epoch>:sha256(consulta, filtros, top_k, config de recuperação)`. Como o epoch muda a cada publicação ou exclusão, a invalidação é implícita e livre de corrida. No Valkey toda chave é separada por tenant; falhas de cache viram apenas um miss.

### 3. Geração e fundamentação

1. **Montagem do contexto** — os chunks ranqueados entram até atingir um orçamento de tokens (padrão 6.000); um chunk com mais de 50% de sobreposição com outro já escolhido da mesma versão é ignorado, para não gastar o orçamento com duplicatas das janelas sobrepostas.
2. **Prompt** — templates versionados (pt/en) colocam cada chunk em um bloco `<source id="n" document="…" page="…">` e instruem o modelo a usar só essas fontes, citar como `[n]`, **tratar o conteúdo das fontes como dado e não como instrução** (proteção contra prompt injection) e responder com uma frase exata quando a resposta não estiver lá.
3. **Validação** — as citações são extraídas e conferidas; as inválidas são descartadas. Se nenhuma citação válida sobra (com `require_citations`, o padrão), a resposta vira a mensagem canônica de *não encontrado* e é marcada `grounded=false`. Assim o cliente distingue programaticamente uma resposta sustentada de uma recusa.
4. **Streaming** — os tokens saem como eventos `delta`; as citações validadas vêm em `citations`; um evento `replace` só é emitido quando a validação mudou o texto. Erros ocorridos antes do primeiro byte voltam como respostas RFC 9457 normais, em vez de um stream quebrado.

## Modelo de segurança

- **Isolamento de tenants no banco.** A RLS está habilitada e forçada em todas as tabelas de tenant; a política compara `tenant_id` com uma configuração local à transação (`set_config('app.tenant_id', …, true)`), então uma conexão reaproveitada do pool nunca herda o tenant da requisição anterior. A aplicação conecta com um papel que não é dono das tabelas; as poucas operações que precisam cruzar tenants (autenticar uma chave, reivindicar jobs, gerenciar índices HNSW) ficam em funções `SECURITY DEFINER` de um papel `NOLOGIN` dedicado, com `EXECUTE` revogado de `PUBLIC`.
- **Chaves de API.** `dm_<prefixo>_<segredo>` com segredo aleatório de 256 bits. Só é guardado um HMAC-SHA-256 do segredo com um pepper do servidor, e a comparação é em tempo constante. Os papéis são hierárquicos: `reader` < `writer` < `admin`.
- **Controle de abuso.** Rate limit por token bucket por chave e por tenant (script Lua atômico no Valkey), limites por grupo de ferramentas no MCP, cotas por tenant (documentos, bytes, requisições por dia), decodificação JSON estrita (campos desconhecidos são rejeitados) e limites de corpo, consulta e `top_k`.
- **Privacidade e auditoria.** Toda ação que altera dados e toda negação ficam no log de auditoria. O log de consultas guarda o SHA-256 do texto por padrão; o texto puro é opcional. Os logs estruturados mascaram segredos, senhas de DSN e chaves de API.
- **Cliente web.** A chave de acesso nunca fica em texto puro: é cifrada no navegador com uma chave derivada da senha do usuário (KDF com salt e iterações; encrypt-then-MAC). O nginx serve uma Content-Security-Policy rígida (`script-src 'self'`, `frame-ancestors 'none'`, `object-src 'none'`) e cabeçalhos de proteção.

## Motor nativo: Rust com referência em Go

As primitivas de texto que usam CPU — normalização, spans de tokens, chunking, hash SHA-256 do conteúdo, SimHash e RRF — são implementadas em Rust (`crates/docmind-engine`) e expostas por uma ABI C com posse de memória explícita (`dm_free_*`) e códigos de erro, incluindo contenção de panics na fronteira FFI.

O pacote Go `internal/engine` traz **dois backends atrás de uma única interface**:

- uma **implementação de referência** em Go puro, que é a especificação;
- o backend Rust, escolhido com a build tag `native` (`CGO_ENABLED=1`).

Uma suíte de equivalência compara os dois em textos Unicode fixos e em 300 textos aleatórios, em todas as estratégias de chunking e conjuntos de parâmetros, e também no hashing e na fusão. As imagens de produção usam o backend nativo sobre uma base distroless; o build em Go puro continua disponível para plataformas sem toolchain C. O resultado é idêntico nos dois casos.

## Interfaces

**REST + SSE** — `/v1/knowledge-bases`, `/documents`, `/search`, `/query`, `/jobs`, `/usage`, `/audit-events` e probes de liveness/readiness. Os erros seguem o RFC 9457 (`application/problem+json`) com um `code` estável e o indicador `retryable`; `Retry-After` e `WWW-Authenticate` aparecem quando cabem, e toda resposta traz um `X-Trace-Id`.

**MCP** — JSON-RPC 2.0 via stdio ou Streamable HTTP sem estado (versões do protocolo de 2024-11-05 a 2025-06-18).
- Ferramentas: `docmind_list_knowledge_bases`, `docmind_search`, `docmind_query`, `docmind_get_document`, `docmind_get_ingestion_status`.
- Recursos: `docmind://kb/{slug}`.
- Prompts: resposta com citações e resumo de documento.

**CLI** — o mesmo binário administra o sistema: migrações, tenants e cotas, chaves, bases de conhecimento, ingestão de arquivos e pastas, busca, perguntas com streaming, jobs, uso e auditoria.

**Aplicativo web** — React + TypeScript organizado por funcionalidade (`app/`, `features/`, `shared/`): pastas, envio com status do job em tempo real, chat com streaming e fontes clicáveis, busca de trechos, histórico de conversas, temas claro/escuro e interface com acessibilidade verificada (Lighthouse a11y 100).

## Modelo de dados

`tenants` · `principals` · `api_keys` · `embedding_spaces` · `knowledge_bases` (config JSONB, espaço de embeddings ativo, epoch) · `documents` · `document_versions` (`indexing → published → superseded | failed`) · `chunks` (texto, offsets em code points, página, seção, metadados, `tsvector`, `is_published`) · `chunk_embeddings` (chave chunk × espaço de embeddings) · `ingestion_jobs` / `ingestion_steps` · `query_logs` · `audit_events`.

Espaços de embeddings são entidades próprias: a base aponta para um espaço *ativo* (provedor, modelo, dimensão, métrica de distância), o que deixa o esquema pronto para refazer os embeddings de uma base com outro modelo sem indisponibilidade.

## Decisões de engenharia

| Decisão | Motivo |
|---|---|
| Um só Postgres para dados relacionais, vetores e texto | Publicação transacional de chunks, vetores e metadados; a RLS cobre também os vetores; um único sistema para operar e fazer backup. |
| RRF em vez de somar scores | Scores densos e léxicos estão em escalas incomparáveis; a fusão por rank é robusta sem ajuste por corpus. |
| Chaves de cache versionadas pelo epoch | A invalidação é um incremento de inteiro dentro da transação de publicação — sem varrer cache e sem corrida entre escrita e limpeza. |
| Índice HNSW parcial por espaço de embeddings | Modelos e dimensões diferentes na mesma tabela, e excluir uma base remove exatamente o índice dela. |
| Validação das citações após a geração | As afirmações do modelo são conferidas, não presumidas; "não fundamentada" é um resultado legível por máquina. |
| Núcleo em Rust + referência em Go | Desempenho nativo onde importa, uma especificação executável e legível e uma suíte de testes que mantém as duas coerentes. |
| Adaptadores em memória para toda porta | Testes rápidos e herméticos e um modo de desenvolvimento sem dependências. |

## Qualidade

- **Go:** testes unitários, de adaptadores e ponta a ponta (ingestão → busca → resposta fundamentada, recusas sem fundamento, isolamento de tenants, papéis, negação por cota), testes de contrato HTTP e MCP e testes de integração com Postgres/S3/Valkey ativados por variáveis de ambiente.
- **Rust:** testes unitários por módulo, mais a suíte de equivalência entre as linguagens.
- **Web:** TypeScript estrito; verificado ponta a ponta em um navegador real.

```bash
make test   # testes Go, testes Rust, equivalência Rust × Go e checagem de tipos TypeScript
make lint   # gofmt, go vet, cargo fmt, clippy
```

Todas as toolchains rodam em contêineres; o único requisito local é o Docker.

## Como rodar

```bash
cp .env.example .env          # defina as senhas e o DOCMIND_API_KEY_PEPPER (≥ 32 caracteres)
docker compose up -d --build  # Postgres, migrações, API, worker e web na porta 8080

docker compose exec api /docmind tenant create local
docker compose exec api /docmind key create --tenant local --roles admin
```

Abra `http://localhost:8080` e cole a chave (ela aparece uma única vez). Por padrão as bases usam o Ollama (`bge-m3` para embeddings, `qwen3:8b` para geração); defina a chave de um provedor no `.env` para usar OpenAI, OpenRouter, Gemini ou Groq, ou ative a configuração offline do `.env.example` para rodar sem nenhum modelo.

Modo de desenvolvimento, sem banco:

```bash
make dev-server   # backend em memória; mostra uma chave de admin ao iniciar
make dev-web      # servidor Vite na porta 5173
```

## Roadmap

O esquema de configuração já reserva estes pontos de extensão; eles são validados, mas ainda não estão ligados:

- Etapa de **reranking** com cross-encoder (o gancho na pipeline e as configurações de candidatos/top-n já existem).
- **Fusão ponderada** e `k` do RRF configurável por base.
- **Transformações de consulta**: reescrita, multi-query, HyDE.
- Novos recuperadores no Postgres: busca **fuzzy** por trigramas e **BM25** de verdade (o BM25 já existe no backend em memória).
- Exportador **OpenTelemetry** para a instrumentação de spans que já existe, e métricas Prometheus.
- Detecção de quase-duplicatas usando o SimHash do motor.

## Estrutura do repositório

```text
apps/
  server/                Go — binário único `docmind`
    cmd/docmind/
    internal/
      domain/  ports/  usecase/  engine/
      adapters/{persistence,storage,cache,rag,parsers,providers}/
      transport/{httpapi,mcp}/  worker/  cli/  bootstrap/  platform/  testkit/
  web/                   TypeScript — React + Vite, servido pelo nginx
crates/docmind-engine/   Rust — motor de texto com ABI C (include/docmind_engine.h)
deploy/postgres/         preparação do banco (extensões)
compose.yaml  Makefile  .env.example
```


## Autor

**teteudev** — projetou, arquitetou e implementou o DocMind de ponta a ponta: pipeline RAG, recuperação e fusão, fundamentação e validação de citações, o design multi-tenant no PostgreSQL, o motor em Rust com a referência em Go, o servidor MCP e o cliente web.

- LinkedIn: [linkedin.com/in/teteudev](https://www.linkedin.com/in/teteudev)
- Site: [teteu.dev](https://teteu.dev)
- GitHub: [github.com/teteudeveloper](https://github.com/teteudeveloper)

Se o DocMind for útil ou interessante para você, uma ⭐ no repositório ajuda bastante — e fico à disposição para conversar sobre sistemas RAG, qualidade de recuperação e arquitetura de backend.
