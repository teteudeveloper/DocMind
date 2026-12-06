GO_IMAGE   := golang:1.26-bookworm
RUST_IMAGE := rust:1-bookworm
DOCKER_GO  := docker run --rm -v $(CURDIR):/w -v docmind-gocache:/root/.cache -v docmind-gomod:/go/pkg/mod -w /w/apps/server $(GO_IMAGE)
CARGO      := docker run --rm -v $(CURDIR):/w -v docmind-cargo:/usr/local/cargo/registry -w /w $(RUST_IMAGE) cargo

.PHONY: install engine dev-server dev-web test test-go test-rust test-native lint up down migrate logs

install:
	cd apps/web && npm ci

# Compila o motor Rust (target/release/libdocmind_engine.a).
engine:
	$(CARGO) build --release --locked

# Servidor em memória, sem banco (os dados somem ao parar). O resto vem do .env.
dev-server:
	docker run --rm -it --name docmind-server --network host --env-file .env \
		-e DOCMIND_STORAGE_BACKEND=memory -e DOCMIND_OBJECT_STORAGE_BACKEND=memory \
		-v $(CURDIR):/w -v docmind-gocache:/root/.cache -v docmind-gomod:/go/pkg/mod -w /w/apps/server \
		$(GO_IMAGE) go run ./cmd/docmind serve

dev-web:
	cd apps/web && npm run dev

test: test-go test-rust test-native
	cd apps/web && npx tsc -p .

test-go:
	$(DOCKER_GO) go test ./...

test-rust:
	$(CARGO) test --locked

# Equivalência entre o motor Rust e a referência em Go.
test-native: engine
	$(DOCKER_GO) sh -c 'CGO_ENABLED=1 go test -tags native ./internal/engine/'

lint:
	$(DOCKER_GO) sh -c 'test -z "$$(gofmt -l .)" && go vet ./...'
	$(CARGO) fmt --check
	$(CARGO) clippy --all-targets -- -D warnings

up:
	docker compose up -d --build

down:
	docker compose down

migrate:
	docker compose run --rm migrate

logs:
	docker compose logs -f api worker
