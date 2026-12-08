# Contributing to deplens

Thanks for helping! deplens is early (see the [roadmap](docs/roadmap.md)). Read the [design](docs/design.md) and the [ADRs](docs/adr/README.md) before larger changes.

Participation follows the [code of conduct](CODE_OF_CONDUCT.md). Report security problems privately, as the [security policy](SECURITY.md) describes.

## Prerequisites

- **Go** (version in `go.mod`)
- **A C compiler**, because the scanner uses tree-sitter through cgo ([ADR-0011](docs/adr/0011-go-backend-typescript-ui.md)):
  - macOS: `xcode-select --install`
  - Linux: `gcc` (e.g. `apt install build-essential`)
  - Windows: MinGW-w64, e.g. `winget install BrechtSanders.WinLibs.POSIX.UCRT`, then add its `mingw64\bin` to `PATH`
- `CGO_ENABLED=1` (default when a C compiler is found)
- For the web UI only: **Node 22+** (pnpm runs through `npx`, pinned in `web/package.json`)

## Everyday commands

```sh
go test -race ./...           # tests
go vet ./...                  # static checks
golangci-lint run             # lint (CI runs it too)
go build -o bin/ ./cmd/deplens
./bin/deplens scan path/to/a/js-project
make ui                       # web UI + binary with the UI embedded
make types                    # regenerate web/src/api/types.ts after changing internal/server/api.go
```

### Python and Rust fixtures

Neither toolchain is needed to build or test deplens. To change the uv fixtures, lock them with `uv lock --no-build`, which runs no package's code, and save what uv itself reports next to each:

```sh
uv tree --frozen --universal --all-groups --no-dedupe > uv-tree.txt
```

The Cargo fixtures are described in [their README](internal/lockfile/cargo/testdata/README.md).

### Working on the web UI

Run the API and the Vite dev server side by side; Vite proxies `/api` to the Go server:

```sh
./bin/deplens ui -port 4000 -no-open -dir path/to/repo        # prints a URL with #token=…
cd web && DEPLENS_API=http://127.0.0.1:4000 npx pnpm dev
```

Open `http://localhost:5173/#token=<token from the first command>`. Never hand-write API types: change the Go structs and run `make types`.

## Architecture rules

- `internal/model` is the domain; it imports nothing from deplens.
- What differs between one packaging ecosystem and another goes behind `internal/ecosystem.Ecosystem` ([ADR-0022](docs/adr/0022-ecosystems.md)). `internal/graph` and `internal/server` must not import an ecosystem's packages; features an ecosystem lacks are declared in its capabilities.
- Formats and external systems (lockfiles, package-manager CLIs, LLM providers, changelog sources) are adapters behind interfaces declared by their consumer.
- `cmd/` only wires; `internal/cli` only parses flags and renders.
- Everything except AI must be deterministic and covered by tests. Prefer table-driven tests and real-world fixtures.
- Significant decisions get an ADR (`docs/adr/template.md`).

## Pull requests

- One topic per PR; describe what and why.
- CI must pass on Linux, macOS and Windows.
- Conventional commit messages are appreciated (`feat:`, `fix:`, `docs:`, `chore:`).
