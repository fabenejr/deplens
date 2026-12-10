# deplens — Design

> Status: draft · Owner: @fabenejr · Last updated: 2026-12-07

## 1. Problem

In monorepos it is hard to answer basic questions about dependencies (Node.js is the first [ecosystem](adr/0022-ecosystems.md) deplens reads):

- Is this package a **direct**, **dev**, **peer**, **optional** or **transitive** dependency — and of which workspace?
- **Why** is this package (or this second version of it) in my tree?
- If I **update**, **remove** or **replace** a library, what breaks — in the dependency graph *and* in my own code?
- Are my workspaces using **different versions** of the same library (drift)?

Existing tools answer pieces of this in text (`pnpm why`, `npm ls`), focus on source-module graphs (`madge`, `dependency-cruiser`) or automate updates without explaining impact (Renovate, Dependabot). deplens combines them into one local, visual, impact-aware tool that also acts as the **single place that governs versions** in a monorepo (the "common").

## 2. Goals and non-goals

**Goals (v1)**

1. Visualize the full dependency graph of a workspace monorepo with typed edges (`prod`, `dev`, `peer`, `optional`).
2. Explain *why* any package is present (all paths up to workspaces).
3. Show where **your code** uses a package, down to the imported symbols.
4. Detect drift, duplicates and peer problems across workspaces.
5. Plan, preview and apply dependency changes (update, remove, align, move to catalog) safely.
6. Optionally use an LLM to interpret changelogs against the symbols you actually use.

**Non-goals (v1)**

- Multiple independent repositories (see [ADR-0002](adr/0002-scope-single-repo-workspaces.md)).
- Writing to source code / codemods ([ADR-0007](adr/0007-write-manifests-only-plan-preview-apply.md)).
- Re-implementing a package-manager resolver ([ADR-0010](adr/0010-simulate-with-package-manager.md)).
- Hosting a service or paying for users' LLM usage ([ADR-0008](adr/0008-byok-pluggable-ai-providers.md)).

## 3. Users and primary flows

Target: developers and platform teams maintaining JS/TS monorepos (pnpm or npm workspaces). Open source (MIT).

| Flow | Entry point | Output |
|---|---|---|
| "What is wrong with my deps?" | `deplens ui` → install map and findings | Declared vs transitive packages; drift, duplicates, peer issues, deprecations |
| "Why is X here?" | Click X / `deplens why X` | Paths to workspaces, edge types, versions |
| "Where do I use X?" | Focus mode on X | Files + imported symbols per workspace |
| "What if I update X to v4?" | Action → plan | Impact set: lockfile diff, peer breaks, API diff for used symbols, AI summary |
| "Align zod across workspaces" | Drift row → align | Plan → preview → apply on a branch |

## 4. Architecture

```
                      ┌──────────────────────────────────────────┐
  browser (web/)  ◄──►│ server   HTTP/JSON API (types → TS gen)  │◄── cli (headless: why/drift/plan --json)
                      └───────┬──────────────┬───────────┬───────┘
                              │              │           │
                         ┌────▼────┐   ┌─────▼────┐ ┌────▼────┐
                         │  graph  │   │ planner  │ │   ai    │ (optional)
                         │ queries │   │ simulate │ │ provider│
                         └────┬────┘   │ diff     │ │ sources │
                              │        │ apply    │ │ cache   │
                         ┌────▼────┐   └────┬─────┘ └─────────┘
                         │  model  │◄───────┘   (domain: Package, Edge, Workspace, ImpactSet)
                         └────▲────┘
                 ┌────────────┼────────────┐
            ┌────┴────┐  ┌────┴────┐  ┌────┴────┐
            │ lockfile│  │ lockfile│  │ scanner │  tree-sitter: imports + symbols
            │  /pnpm  │  │  /npm   │  │         │
            └─────────┘  └─────────┘  └─────────┘
```

**Principles**

- **Ports and adapters.** `internal/model` is the domain and depends on nothing. Lockfile formats, the package-manager CLI, LLM providers and changelog sources are adapters behind interfaces defined next to their consumers.
- **Deterministic core, optional AI.** Everything except changelog interpretation is computed and testable. AI consumes the structured impact set and must cite sources ([ADR-0006](adr/0006-deterministic-impact-set-optional-ai.md)).
- **Read is cheap, write is explicit.** Reading the current state is offline and instant. Any change goes through *plan → preview → apply* using the real package manager.
- **One binary.** Go backend with the web UI embedded via `go:embed`; distributed via npm platform packages so `npx deplens` works ([ADR-0011](adr/0011-go-backend-typescript-ui.md)).

### 4.1 Domain model (sketch)

```go
type PackageID struct{ Name, Version string }         // "react@19.1.0"
type EdgeKind string                                  // prod | dev | peer | optional
type Edge struct {
    From, To  NodeID   // a workspace or a package
    Kind      EdgeKind
    Range     string   // requested range, e.g. "^19.0.0"
}
type Workspace struct{ Name, Path string }
type Graph struct { Workspaces, Packages, Edges ... }   // built by a lockfile adapter

type CodeRef struct {
    Workspace, File string; Line int
    Specifier string    // "lodash/merge"
    Symbols   []string  // ["merge"], "*" for namespace, "default"
    Kind      string    // esm | cjs | dynamic | reexport | type-only
}
type ImpactSet struct { LockfileDiff, PeerIssues, APIDiff, AffectedRefs ... }
```

### 4.2 Package layout

```
cmd/deplens/            entrypoint (cli wiring only)
internal/model/         domain types, no dependencies
internal/ecosystem/     what one packaging ecosystem provides (ADR-0022); node/ composes the Node.js parts, rust/ reads Cargo (ADR-0024)
internal/lockfile/      Adapter interface + pnpm/, npm/, cargo/ implementations
internal/npmsemver/     npm's version ordering and ranges
internal/cargosemver/   Cargo's version ordering and requirements
internal/graph/         queries: why, drift, duplicates, peers
internal/scanner/       parallel, .gitignore-aware source walk; javascript/ extracts imports with tree-sitter
internal/refs/          imports resolved against the graph; undeclared imports; noderefs/ adds Node.js rules
internal/planner/       simulate in a temp copy, impact set, apply on a git branch; nodeplan/ edits package.json and the pnpm catalog
internal/registry/      npm registry client: manifests, integrity-checked tarballs
internal/changelog/     changelog sections from tarballs, GitHub Releases, repositories
internal/apidiff/       exported API of .d.ts files and its diff between versions
internal/ai/            Provider interface + Gemini, Anthropic and OpenAI-compatible adapters
internal/aiconfig/      chosen provider, keychain storage, browser sign-ins
internal/explain/       evidence, the exact payload sent to a provider, cited reports
internal/cache/         on-disk JSON cache
internal/vuln/          known vulnerabilities: OSV.dev (default) and the Snyk CLI, behind one Source
internal/server/        HTTP API + embedded web assets
web/                    React + Vite + TypeScript UI (generated API types)
docs/                   design, ADRs, roadmap
```

## 5. Key decisions

All decisions are recorded as ADRs in [`docs/adr`](adr/README.md).

## 6. Risks

| Risk | Mitigation |
|---|---|
| cgo (tree-sitter) breaks builds on some platform | M0 spike; native CI runners per OS; fallback: TS scanner subprocess (ADR-0011) |
| Lockfile formats change between PM versions | Adapter per format version; real-world fixtures; compare with `pnpm why` |
| Graph too large to be useful | Dashboard-first UX; focus mode instead of full graph (ADR-0009) |
| LLM hallucinations erode trust | Every claim cites a changelog excerpt or diff entry; uncited = "guess" |
| Simulation slow / needs network | Cache; progress in UI; only on explicit user action |

## 7. Roadmap

See [roadmap.md](roadmap.md).
