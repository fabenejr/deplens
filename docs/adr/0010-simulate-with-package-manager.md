# 0010. Simulate changes with the package manager's lockfile-only mode

- Status: Accepted
- Date: 2026-12-07

## Context

To show the "after" state of a change, deplens must know how the tree resolves. Re-implementing pnpm/npm resolution (hoisting, overrides, peer auto-install, dedupe, pre-release ranges) is a project of its own and would diverge from reality.

## Decision

The planner copies the manifests (root and workspace `package.json`, lockfile, `pnpm-workspace.yaml`, `.npmrc`) to a temporary directory, applies the change there, and runs the package manager in lockfile-only mode (`pnpm install --lockfile-only`, `npm install --package-lock-only`). Old and new lockfiles both go through the normalized adapter and are diffed. The "apply" step reuses the simulated result.

## Consequences

- The preview matches exactly what will happen; private registries and auth from `.npmrc` work automatically.
- Simulation takes seconds and needs network; mitigated by caching and progress reporting. Reading the current state stays offline and instant.
- The package manager must be installed; deplens detects and reports its version.
