GO_IMAGE := golang:1.25-alpine
GO       := docker run --rm -v $(CURDIR)/apps/api:/src -v docmind-gocache:/root/.cache -w /src $(GO_IMAGE)

.PHONY: install dev-api dev-web test lint up down

install:
	cd apps/web && npm ci

dev-api:
	docker run --rm -it --name docmind-api --network host --env-file .env \
		-v $(CURDIR)/apps/api:/src -v docmind-gocache:/root/.cache -w /src $(GO_IMAGE) go run ./cmd/api

dev-web:
	cd apps/web && npm run dev

test:
	$(GO) go test ./...
	cd apps/web && npx tsc -p .

lint:
	$(GO) sh -c 'test -z "$$(gofmt -l .)" && go vet ./...'

up:
	docker compose up -d --build

down:
	docker compose down
