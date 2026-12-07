# 0006. Deterministic impact set; AI is an optional interpreter

- Status: Accepted
- Date: 2026-12-07

## Context

LLMs can read changelogs and migration guides, which are unstructured. They are unreliable at reasoning over large graphs or codebases and can invent breaking changes.

## Decision

A deterministic engine computes an **impact set** for every planned change: lockfile diff, new/removed duplicates, peer violations, `.d.ts` API diff filtered to symbols the code uses, and affected workspaces/files. The AI layer is optional and only receives the impact set plus changelog/release-note excerpts. Every AI claim must cite either an excerpt or an impact-set entry; uncited claims are shown as "guess".

## Consequences

- deplens is fully useful without AI, which matters for adoption.
- The impact set is JSON and snapshot-testable.
- Only minimal data is sent to a model (names, versions, symbols, short call-site snippets with consent).
