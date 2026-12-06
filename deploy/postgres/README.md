# PostgreSQL for DocMind

*[Português abaixo](#português)*

DocMind runs on the official `pgvector/pgvector:pg17` image. pgvector provides the vector type and HNSW indexes; `unaccent` and `pg_trgm` ship with PostgreSQL.

- [`initdb/01-extensions.sql`](initdb/01-extensions.sql) creates the extensions when the data volume is first initialized (mounted at `/docker-entrypoint-initdb.d/`).
- Schema, roles and Row-Level Security policies come from the embedded migrations in [`apps/server/internal/adapters/persistence/postgres/migrations/`](../../apps/server/internal/adapters/persistence/postgres/migrations/).

## Roles

| Role | Login | Purpose |
|---|---|---|
| database owner | yes | Runs migrations only (`DOCMIND_DATABASE_OWNER_URL`). |
| `docmind_app_group` | no | Privileges of the application; RLS applies to it. |
| application user | yes | Member of `docmind_app_group` (`DOCMIND_DATABASE_URL`). Created by the migrator if missing. |
| `docmind_definer` | no | Owns the `SECURITY DEFINER` functions that must cross tenants (key authentication, job claiming, HNSW index management). |

Tenant isolation is enforced by RLS (`ENABLE` + `FORCE`) using a transaction-local `app.tenant_id` setting, so pooled connections never carry a tenant between requests.

## Migrations

```bash
DOCMIND_DATABASE_OWNER_URL=postgres://postgres:<password>@127.0.0.1:5432/docmind \
DOCMIND_DATABASE_URL=postgres://docmind_app:<password>@127.0.0.1:5432/docmind \
docmind db upgrade
```

With Docker Compose, the `migrate` service runs this automatically before the API and the worker start.

---

## Português

O DocMind usa a imagem oficial `pgvector/pgvector:pg17`. O pgvector traz o tipo vetorial e os índices HNSW; `unaccent` e `pg_trgm` vêm com o PostgreSQL.

- `initdb/01-extensions.sql` cria as extensões na primeira inicialização do volume.
- Esquema, papéis e políticas de RLS vêm das migrações embutidas em `apps/server/internal/adapters/persistence/postgres/migrations/`.
- **Papéis:** o dono do banco só roda as migrações; a aplicação conecta com um usuário membro de `docmind_app_group`, sujeito à RLS; `docmind_definer` é dono das funções `SECURITY DEFINER` que precisam cruzar tenants.
- **Isolamento:** RLS (`ENABLE` + `FORCE`) com `app.tenant_id` definido por transação, então conexões do pool nunca levam o tenant de uma requisição para outra.
- **Migrações:** `docmind db upgrade` com `DOCMIND_DATABASE_OWNER_URL` e `DOCMIND_DATABASE_URL`. No Docker Compose, o serviço `migrate` faz isso antes de subir a API e o worker.

---

Part of [DocMind](https://github.com/teteudeveloper/DocMind) — by **teteudev** · [LinkedIn](https://www.linkedin.com/in/teteudev) · [teteu.dev](https://teteu.dev) · [GitHub](https://github.com/teteudeveloper)
