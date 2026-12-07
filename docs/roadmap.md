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

## M2 — Web UI  ← next
- [ ] Local server (loopback, session token) + `go:embed` assets
- [ ] Go → TypeScript type generation
- [ ] Problems dashboard, focus mode, edge filters

## M3 — Code references + npm
- [ ] Scanner wired into the graph (files + symbols per workspace)
- [ ] `tsconfig` paths / workspace aliases
- [ ] Respect `.gitignore`; parallel scanning (one parser per worker)
- [ ] npm `package-lock.json` v3 adapter

## M4 — Planner
- [ ] Simulation via `--lockfile-only` in a temp copy
- [ ] Impact set (lockfile diff, peers, `.d.ts` API diff)
- [ ] Apply on a branch with rollback; align drift; move to catalog

## M5 — AI
- [ ] `ai.Provider` + Gemini adapter (BYOK)
- [ ] Changelog sources (npm tarball, GitHub Releases) + cache
- [ ] Cited impact reports in focus mode
