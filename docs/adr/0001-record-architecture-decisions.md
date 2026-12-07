# 0001. Record architecture decisions

- Status: Accepted
- Date: 2026-12-07

## Context

deplens is open source and will have contributors who were not part of the initial design conversation. They need to know not only *what* was decided but *why*, so they can tell when a decision no longer holds.

## Decision

We keep Architecture Decision Records in `docs/adr`, one file per decision, numbered sequentially, using the template in `template.md`. Accepted ADRs are not edited; a new ADR supersedes an old one.

## Consequences

- Design rationale lives next to the code and is reviewed in pull requests.
- Changing a significant decision requires writing down why, which is a small but deliberate cost.
