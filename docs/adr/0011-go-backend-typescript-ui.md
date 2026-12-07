# 0011. Go backend, TypeScript UI, tree-sitter scanner

- Status: Accepted
- Date: 2026-12-07

## Context

The maintainer wants Go for performance and learning, and TypeScript for the UI. Go has no obvious stable public JS/TS parser; options were tree-sitter via cgo, a TypeScript scanner run as a subprocess, or a hand-written lexer.

## Decision

- **Go** for everything except the UI: `model`, `lockfile`, `graph`, `scanner`, `planner`, `ai`, `server`, CLI — one binary.
- **TypeScript** (React + Vite) for `web/`, embedded in the binary with `go:embed`.
- The contract between them is the HTTP/JSON API; TypeScript types are **generated from Go structs** so frontend and backend cannot drift.
- The scanner uses **tree-sitter** through the official Go bindings (`github.com/tree-sitter/go-tree-sitter`) with the TypeScript, TSX and JavaScript grammars.
- Because of cgo, release binaries are built on **native CI runners** per OS/arch (no cross-compilation).
- Distribution follows the esbuild/Turborepo pattern: an npm package with per-platform `optionalDependencies` carrying the binary, so `npx deplens` works; binaries are also attached to GitHub Releases.
- **M0 spike** validates tree-sitter + cgo on Windows/macOS/Linux before further investment. Fallback if it fails: a TypeScript scanner subprocess (`oxc-parser`) behind the same `scanner` interface.

## Consequences

- Fast single binary; no Node runtime in the backend.
- Contributors need a C compiler for local builds (documented in CONTRIBUTING).
- Two languages in one repository; the generated-types boundary keeps it manageable.
