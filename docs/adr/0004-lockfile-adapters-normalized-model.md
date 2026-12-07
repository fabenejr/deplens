# 0004. Lockfile adapters over a normalized model (pnpm + npm first)

- Status: Accepted
- Date: 2026-12-07

## Context

Every package manager encodes the resolved tree differently. `pnpm-lock.yaml` lists importers (workspaces) and encodes how peers were resolved in its keys; `package-lock.json` v3 is a flat map of `node_modules` paths where peers must be inferred from each package's `peerDependencies`; Yarn Berry and Bun have their own formats.

## Decision

Each format is read by an adapter implementing a `lockfile.Adapter` interface that produces a normalized `model.Graph`: nodes `name@version`, workspaces, and typed edges (`prod`, `dev`, `peer`, `optional`) with the requested range and origin. The rest of the system only knows the normalized model. v1 ships pnpm (first) and npm adapters. Yarn and Bun are later adapters.

## Consequences

- Graph queries, UI, planner and AI are format-agnostic.
- Adapters are the most format-sensitive code and need real-world fixtures, validated against `pnpm why` / `npm ls`.
- Some information exists only in some formats (e.g. pnpm peer suffixes); the model must allow "unknown" rather than guessing.
