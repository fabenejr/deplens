# 0020. 3D view of the chain graph

- Status: Accepted
- Date: 2026-12-07
- Amends: [0009](0009-dashboard-first-focused-graph.md)

## Context

The flat chain graph gets crowded when many chains converge on one package: edges cross and run over nodes. Users also asked for a full-screen graph and a more expressive way to look around it.

## Decision

The focused graph (ADR-0009 still applies: one package, not the whole tree) can be shown in 2D or 3D, inline or full screen. 2D stays the default. The 3D view uses three.js, reuses the 2D layout's columns and places each column on a ring, so chains still read left to right. Moving dots show the direction of each link. In both views, pointing at a node keeps only the paths through it.

three.js is bundled with the UI (the CSP of ADR-0014 allows no remote script) and loaded only when the 3D view is opened. With reduced motion requested, nothing moves on its own. Without WebGL the view says so and 2D keeps working.

## Consequences

- The binary grows by the size of the three.js chunk.
- The 3D view is a second renderer of the same data to maintain; the graph model is shared between them.
- Labels of package nodes in 3D are buttons, but orbiting needs a pointer. Everything the view shows is also reachable in 2D.
