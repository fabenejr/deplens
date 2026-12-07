.PHONY: build build-ui ui test vet lint run types

# Go-only build: serves a placeholder page instead of the web UI.
build:
	CGO_ENABLED=1 go build -o bin/ ./cmd/deplens

# Web UI bundle, written to internal/webui/dist for go:embed.
build-ui:
	npx -y pnpm@10.34.9 -C web install --frozen-lockfile
	npx -y pnpm@10.34.9 -C web build

# Release-like binary with the UI embedded.
ui: build-ui
	CGO_ENABLED=1 go build -tags embedui -o bin/ ./cmd/deplens

test:
	CGO_ENABLED=1 go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run

run: build
	./bin/deplens scan .

# Regenerate web/src/api/types.ts from internal/server/api.go.
types:
	go run github.com/gzuidhof/tygo@v0.2.21 generate
