# syntax=docker/dockerfile:1

FROM golang:1.26.12-alpine AS build
WORKDIR /src

RUN --mount=type=bind,source=go.mod,target=go.mod \
    --mount=type=bind,source=go.sum,target=go.sum \
    --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/relay ./cmd/relay && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/worker ./cmd/worker && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/seed ./cmd/seed && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/import ./cmd/import

FROM gcr.io/distroless/static-debian12:nonroot AS runtime
WORKDIR /app
COPY --from=build --link /out/api /app/api
COPY --from=build --link /out/relay /app/relay
COPY --from=build --link /out/worker /app/worker
COPY --from=build --link /out/migrate /app/migrate
COPY --from=build --link /out/seed /app/seed
COPY --from=build --link /out/import /app/import
COPY --from=build --link /src/migrations /app/migrations
USER nonroot:nonroot
EXPOSE 8080
LABEL org.opencontainers.image.title="jobrelay"
CMD ["/app/api"]
