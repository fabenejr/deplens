# 0012. Ship in independently releasable milestones

- Status: Accepted
- Date: 2026-12-07

## Context

The v1 scope is large. Building it all before releasing anything is a common way for side projects to die.

## Decision

Deliver in milestones, each releasable on its own (from M1 on, as `0.x` releases):

| Milestone | Scope |
|---|---|
| M0 | Spike: tree-sitter + cgo on all OSes |
| M1 | pnpm adapter + core + headless CLI: `why`, `drift`, `dupes`, `peers` (`--json`) |
| M2 | Web UI: dashboard + focus mode + edge filters |
| M3 | Scanner (files + symbols) + npm adapter |
| M4 | Planner: simulate, preview, apply/rollback, align drift, move to catalog |
| M5 | AI layer (Gemini), changelog sources, cache |

v1.0 = M0–M5. Correctness is measured against 3–5 large real-world open-source monorepo lockfiles kept as fixtures, comparing `deplens why` with `pnpm why`.

## Consequences

- Early feedback from users after M1/M2.
- AI comes last because it consumes the M4 impact set.
