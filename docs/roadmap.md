# Roadmap

See [ADR-0012](adr/0012-incremental-milestones.md) for the rationale.

## M0 — Spike: tree-sitter + cgo  ✅ done
- [x] `internal/scanner` extracts imports and symbols from `.ts/.tsx/.js/.jsx/.mjs/.cjs`
- [x] Covers ESM, type-only, namespace, default, re-exports, CommonJS `require` (incl. destructuring), dynamic `import()`
- [x] Experimental `deplens scan <dir>` command
- [x] Skips `node_modules`, build output and nested git checkouts/worktrees
- [x] Validated locally on Windows: ~1.5k files in ~3 s on a real pnpm monorepo (sequential)
- [x] CI green on ubuntu, macos and windows runners (cgo)
- [x] Decision: keep tree-sitter (ADR-0011 stands; no fallback needed)

## M1 — Core + headless CLI  ✅ done
- [x] `internal/model` domain types; package instances as nodes ([ADR-0013](adr/0013-package-instances-as-graph-nodes.md))
- [x] pnpm lockfile adapter (format 9.x: pnpm 9, 10) → normalized graph: catalogs, `workspace:` links, npm aliases, optional deps, resolved peers, deprecations
- [x] `deplens why <pkg>[@version]`, `drift`, `dupes`, `peers` with `-json` and `-check` (exit 1 for CI)
- [x] Real pnpm 10 fixture; `peers` matches pnpm's own warnings exactly
- [x] Validated against `pnpm why` on a 3k-line real lockfile: direct dependents identical for 15/15 packages; queries run in ~35 ms
- [ ] Larger committed real-world fixtures (open-source monorepos) — carried over to M2

## M2 — Web UI  ✅ done
- [x] Local server: loopback only, per-run session token, Host check, strict CSP ([ADR-0014](adr/0014-local-server-security-and-embedded-ui.md))
- [x] UI embedded with `go:embed` behind the `embedui` build tag; Go-only builds serve a placeholder
- [x] Go → TypeScript type generation (tygo), checked in CI
- [x] Problems dashboard (drift, broken peers, duplicates, deprecated) and focus mode (chains graph, dependents, dependencies, peers, edge-kind filters)
- [x] Install map on the overview (every installed package, declared or transitive, filtered by workspace); light and dark themes
- [x] Chain graph: full screen, path highlighting and an optional 3D view ([ADR-0020](adr/0020-3d-view-of-the-chain-graph.md))

## M3 — Code references + npm  ✅ done
- [x] Scanner wired into the graph: every import resolved to the exact installed instance of its workspace ([ADR-0015](adr/0015-resolving-code-references.md))
- [x] `tsconfig`/`jsconfig` `paths` and `baseUrl` (with `extends`); workspace self-references; framework-provided modules
- [x] Undeclared imports as a problem (CLI `undeclared -check`, dashboard section)
- [x] `deplens refs <pkg>` and a "where your code imports it" section in focus mode, with symbol counts
- [x] Respect `.gitignore` without running git; parallel scanning (one parser per worker): ~1.5k files in ~1.7 s
- [x] npm `package-lock.json` v2/v3 adapter with Node.js folder resolution; edges match `npm ls` on the fixture and on a real 14-workspace repo
- [ ] Larger committed real-world fixtures — carried over to M4
- [ ] Unused declared dependencies — needs layer 3 heuristics (configs, scripts) to avoid noise

## M4 — Planner  ✅ done
- [x] Operations: update, remove, replace, align, move to the pnpm catalog, with a workspace filter ([ADR-0016](adr/0016-planning-and-applying-changes.md))
- [x] Format-preserving edits of `package.json` and `pnpm-workspace.yaml` (key order, indentation, CRLF, comments)
- [x] Simulation with `pnpm`/`npm` in lockfile-only mode in a temporary copy, scripts off; verified against the registry for both managers
- [x] Impact set: file diffs, version changes, direct changes, problems introduced/fixed, code that imports what changes, imports that will break
- [x] Apply on a new git branch with your hooks; refuses dirty trees and stale plans; full rollback on failure; no install runs
- [x] `deplens plan <op> ... [-apply]`; UI: change panel in focus mode, Align / Move to catalog on drift rows, plan page with Commit button
- [ ] `.d.ts` API diff — moved to M5 (needs tarballs)
- [ ] Named catalogs, `overrides`/`resolutions`
- [ ] Larger committed real-world fixtures — carried over

## M5 — AI  ✅ done
- [x] `ai.Provider` + Gemini adapter ([ADR-0017](adr/0017-explaining-changes.md))
- [x] Anthropic, OpenAI, OpenRouter, Ollama and compatible adapters; `deplens auth` ([ADR-0018](adr/0018-ai-providers-and-credentials.md))
- [x] `deplens mcp` server and Sign in with ChatGPT ([ADR-0019](adr/0019-mcp-server-and-chatgpt-sign-in.md))
- [x] AI settings in the web UI ([ADR-0021](adr/0021-ai-settings-in-the-web-ui.md))
- [x] Registry client (`.npmrc` registries, integrity-checked tarballs, bounded extraction) + on-disk cache
- [x] Changelog sources: tarball changelog, GitHub Releases, repository `CHANGELOG.md`; budgeted excerpts
- [x] `.d.ts` API diff between versions, filtered to the symbols your code imports and the types they mention
- [x] Exact payload preview and consent by hash; reports whose claims cite evidence ids or are marked as guesses
- [x] `deplens explain <pkg> [from] <to>` (`-no-ai`, `-dry-run`, `-json`); "What changes in …" section on the plan page
- [ ] Authenticated registries, `@types/*` packages, subpath exports
- [ ] More providers; explanations in focus mode outside a plan
