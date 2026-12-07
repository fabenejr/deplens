.PHONY: build test vet lint run

build:
	CGO_ENABLED=1 go build -o bin/ ./cmd/deplens

test:
	CGO_ENABLED=1 go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run

run: build
	./bin/deplens scan .
