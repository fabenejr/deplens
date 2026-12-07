# 0003. Local CLI serving an embedded web UI

- Status: Accepted
- Date: 2026-12-07

## Context

Options were a CLI with a local web UI, a VS Code extension, a desktop app, or a SaaS. Dependency graphs need screen space; many teams cannot send source or lockfiles to a third party.

## Decision

deplens ships as a CLI. `deplens` (or `npx deplens`) starts a local HTTP server bound to `127.0.0.1` and opens the browser. All analysis is in a reusable core; the CLI also offers headless commands (`why`, `drift`, `plan ... --json`) for scripts and CI. A VS Code extension may come later as a thin client of the same API.

## Consequences

- Works with any editor; nothing leaves the machine unless the user enables AI.
- The local server must be hardened (loopback only, random per-session token, no CORS) because any local page can try to call it.
- Headless mode makes deplens usable in CI (e.g. fail on new drift).
