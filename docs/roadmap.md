# Roadmap

See [ADR-0012](adr/0012-incremental-milestones.md) for the rationale.

## M0 — Spike: tree-sitter + cgo  ← current
- [x] `internal/scanner` extracts imports and symbols from `.ts/.tsx/.js/.jsx/.mjs/.cjs`
- [x] Covers ESM, type-only, namespace, default, re-exports, CommonJS `require` (incl. destructuring), dynamic `import()`
- [x] Experimental `deplens scan <dir>` command
- [x] Skips `node_modules`, build output and nested git checkouts/worktrees
- [x] Validated locally on Windows: ~1.5k files in ~3 s on a real pnpm monorepo (sequential)
- [ ] CI green on ubuntu, macos and windows runners (cgo)
- [ ] Decision recorded: keep tree-sitter or fall back to TS subprocess

## M1 — Core + headless CLI
- [ ] `internal/model` domain types
- [ ] pnpm lockfile adapter (v9 format) → normalized graph
- [ ] `deplens why <pkg>`, `drift`, `dupes`, `peers` with `--json`
- [ ] Real-world lockfile fixtures; compare with `pnpm why`

## M2 — Web UI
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
