# 0013. Package instances as graph nodes

- Status: Accepted
- Date: 2026-12-07

## Context

pnpm can install the same `name@version` several times, once per distinct peer resolution (`next@15.3.0(react@19.1.0)` vs `next@15.3.0(react@18.3.1)`). These variants are a real cause of duplicated code and unexpected behavior, and hiding them would make `why` and `dupes` lie. On the other hand, users think in `name@version`.

## Decision

- A graph node is one **installed instance**. Its `ID` is the lockfile's instance key (for pnpm, the snapshot key with the peer suffix); `Name` and `Version` are shared by instances of the same package.
- Workspaces are nodes too (`Kind = workspace`), so paths always start at a workspace.
- Edge kinds are `prod`, `dev`, `optional` and `peer`. An edge is `peer` when the target's name is a declared peer of the source package, even if the lockfile lists it under `dependencies` or `optionalDependencies`.
- npm aliases keep the real package as the target and record the alias name on the edge.
- Queries group by `name@version` by default and surface instance counts when there is more than one.

## Consequences

- Peer-variant duplication is visible ("next@15.3.0 is installed 2× because of different react peers").
- Formats without instances (npm) simply produce one instance per `name@version`.
