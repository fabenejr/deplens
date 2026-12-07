# 0007. Write manifests only, through plan → preview → apply

- Status: Accepted, amended by [0016](0016-planning-and-applying-changes.md) (apply commits the simulated lockfile and does not run install)
- Date: 2026-12-07

## Context

"Manage dependencies easily" means deplens writes to the repository. Levels considered: read-only (print commands), write manifests, or also rewrite source code (codemods/AI patches).

## Decision

deplens writes only `package.json` files and pnpm catalogs (`pnpm-workspace.yaml`), always through a three-step flow:

1. **Plan**: compute manifest diff + impact set (via simulation, ADR-0010).
2. **Preview**: show the diff and impact to the user.
3. **Apply**: requires a clean git working tree, creates a branch, writes manifests and runs the package manager's own install; on failure everything is reverted.

The lockfile is never edited by hand. Source code is never modified in v1; AI may suggest code migrations as copyable before/after snippets.

Version governance — drift detection, one-click alignment, moving repeated dependencies to catalogs — is a core v1 feature, not an add-on.

## Consequences

- Safe by construction; easy to review as a normal git diff.
- Code migrations stay manual in v1.
