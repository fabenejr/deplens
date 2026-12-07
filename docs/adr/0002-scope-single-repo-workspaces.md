# 0002. Scope v1 to a single repository with workspaces

- Status: Accepted
- Date: 2026-12-07

## Context

"Managing dependencies like a common package" could mean (a) a monorepo with workspaces that should share versions, (b) several independent repositories that should stay aligned, or (c) a single project. (b) requires repository access, authentication, synchronization and most likely a hosted service.

## Decision

v1 targets a single repository, with or without workspaces (npm/pnpm workspaces; Nx/Turborepo setups on top of them). The lockfile of that repository is the source of truth. A single non-workspace project is treated as a monorepo with one workspace.

## Consequences

- All state is local and deterministic; no server, no auth.
- Version governance ("the common") means aligning versions across workspaces and, for pnpm, catalogs.
- Multi-repository governance is explicitly out of scope and would need its own ADR.
