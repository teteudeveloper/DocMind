# Build context: the repository root (the native engine lives in crates/).
#   docker build -f apps/server/Dockerfile .                      -> native image (Rust engine via cgo)
#   docker build -f apps/server/Dockerfile --target runtime-go .  -> pure Go image

ARG VERSION=dev

# ---------------------------------------------------------------- Rust engine
FROM rust:1-bookworm AS engine
WORKDIR /src
COPY Cargo.toml Cargo.lock ./
COPY crates ./crates
RUN cargo build --release --locked -p docmind_engine

# ---------------------------------------------------------------- Go sources
FROM golang:1.26-bookworm AS source
WORKDIR /src/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server ./
RUN mkdir -p /data/objects

FROM source AS build-native
ARG VERSION
COPY crates/docmind-engine/include /src/crates/docmind-engine/include
COPY --from=engine /src/target/release/libdocmind_engine.a /src/target/release/libdocmind_engine.a
RUN CGO_ENABLED=1 go build -tags native -trimpath \
      -ldflags="-s -w -X docmind/server/internal/cli.Version=${VERSION}" \
      -o /out/docmind ./cmd/docmind

FROM source AS build-go
ARG VERSION
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w -X docmind/server/internal/cli.Version=${VERSION}" \
      -o /out/docmind ./cmd/docmind

# ---------------------------------------------------------------- images
FROM gcr.io/distroless/static-debian12:nonroot AS runtime-go
COPY --from=build-go /out/docmind /docmind
COPY --from=source --chown=nonroot:nonroot /data /data
ENV DOCMIND_OBJECT_STORAGE_PATH=/data/objects
EXPOSE 8080
ENTRYPOINT ["/docmind"]
CMD ["serve"]

# The Rust static library needs glibc and libgcc: distroless/cc has both.
FROM gcr.io/distroless/cc-debian12:nonroot AS runtime
COPY --from=build-native /out/docmind /docmind
COPY --from=source --chown=nonroot:nonroot /data /data
ENV DOCMIND_OBJECT_STORAGE_PATH=/data/objects
EXPOSE 8080
ENTRYPOINT ["/docmind"]
CMD ["serve"]
