# 0009. Problems dashboard first, focused graph on demand

- Status: Accepted
- Date: 2026-12-07

## Context

A medium monorepo has 1,500–3,000 nodes. Rendering the whole graph produces an unreadable "hairball" — the main reason dependency visualizers get abandoned.

## Decision

- The landing view is a **problems dashboard**: drift across workspaces, duplicates, unmet/conflicting peers, outdated packages. Every row is clickable.
- Clicking a package opens **focus mode**: upward paths to workspaces ("why is this here"), expandable downward dependencies, code references (files + symbols), and actions (update / remove / replace → plan).
- Edges are filterable and visually distinct by kind (`prod`, `dev`, `peer`, `optional`).
- The full graph is an advanced view.

## Consequences

- The UI answers "what is wrong?" before "what exists?".
- Focus-mode graphs stay small, so layout and rendering are cheap.
