# 0016. Planning and applying changes

- Status: Accepted
- Date: 2026-12-07
- Amends: [0007](0007-write-manifests-only-plan-preview-apply.md), [0010](0010-simulate-with-package-manager.md)

## Context

M4 turns deplens from a viewer into a tool that changes dependencies. ADR-0007 fixed the shape (plan, then preview, then apply; manifests only) and ADR-0010 fixed the method (let the package manager resolve in lockfile-only mode). Several details were still open: which operations exist and what exactly each one edits, how a simulation is isolated, what the impact set contains, what "apply" writes and runs, and how the local server accepts writes safely.

## Decision

### Operations (`internal/planner`)

| Op | What it edits |
|---|---|
| `update <pkg> [range]` | The range in `dependencies`, `devDependencies` and `optionalDependencies` of every workspace that declares it. Peer ranges are a promise to consumers and are left alone. A `catalog:` specifier updates the catalog entry instead; an `npm:x@R` alias keeps its target. No range means `^<latest>` from `<pm> view <pkg>@latest version`. |
| `remove <pkg>` | All four sections, peers included. |
| `replace <old> <new> [range]` | Removes the old package and adds the new one in the same sections. |
| `align <pkg> [range]` | Like update, across workspaces; the default range is the one used by the workspace with the highest resolved version. |
| `catalog <pkg> [range]` | pnpm only: writes the default `catalog:` in `pnpm-workspace.yaml` and sets each declaration to `catalog:`. |

All ops take an optional workspace filter. Local packages (`workspace:`, `link:`, `file:` specifiers, or any name that is a workspace of the repository) are refused. Named catalogs are not supported yet.

Package names are validated (npm rules, never starting with `-`, `.` or `_`), and ranges may not contain control characters. Edits are made on the original bytes with a span-preserving JSON parser and a line-based YAML editor, so formatting, key order, comments, indentation and line endings are kept. New keys go in sorted position when the section is already sorted.

### Simulation

The inputs that decide resolution are copied into a new temporary directory: root and workspace `package.json` files, the lockfile, `pnpm-workspace.yaml`, `.npmrc` files, `.pnpmfile.cjs` and `patches/`. Paths come from the lockfile's workspace list and must be clean relative paths; symlinks are not followed, and sizes are capped. The edited manifests are written there and the package manager runs with a fixed argument list, which never contains a package name:

- `pnpm install --lockfile-only --ignore-scripts --no-frozen-lockfile`
- `npm install --package-lock-only --ignore-scripts --no-audit --no-fund`

The run has a 3-minute timeout. The resulting lockfile is parsed with the normal adapters. A `Runner` interface lets tests replace the package manager; tests against the registry run only with `DEPLENS_NETWORK_TESTS=1`.

### Impact set

The impact set is computed deterministically (ADR-0006) by comparing the graph before and after:

- line diffs of the edited files (the lockfile only reports its counts);
- installed versions per package name;
- direct dependency changes per workspace and dependency kind;
- health findings introduced and fixed (drift, duplicates, peers, deprecations, undeclared imports). Undeclared imports are recomputed against the new graph with the same scanned files, so imports that will break are visible before anything is written;
- the code that imports any package whose version changes or that goes away, with the symbols it uses.

The `.d.ts` API diff mentioned in the roadmap needs package tarballs, so it moves to M5 together with changelog fetching.

### Apply

Apply requires a git repository on a branch with no uncommitted changes to tracked files, and refuses a plan whose inputs changed since it was made (SHA-256 of every copied input). It then:

1. creates `deplens/<op>-<pkg>-<id>` from the current branch;
2. writes the edited manifests and the lockfile produced by the simulation;
3. runs `git add` and `git commit` with the user's hooks. Hooks are not bypassed.

On any failure the original bytes are restored, the original branch is checked out again and the new branch is deleted. Git always runs with `core.fsmonitor=false`.

**This amends ADR-0007:** deplens does not run `install` after applying. Installing runs lifecycle scripts of every package, which deplens never does on the user's behalf. The resulting lockfile is the one the package manager itself produced in the simulation. The CLI and the UI tell the user to run `<pm> install` next.

### Server writes

`POST /api/plans`, `GET /api/plans/{id}` and `POST /api/plans/{id}/apply` follow ADR-0014. In addition, writes require an `Origin` header equal to the server's own origin, `Sec-Fetch-Site: same-origin` when present, and `Content-Type: application/json`. A cross-site page can send none of these without CORS, and deplens enables no CORS. One resolution or apply runs at a time (others get 409). Plans live in memory (the 20 most recent). The per-request write deadline is extended for these calls only. After an apply, the server reloads the lockfile and swaps its state atomically.

### Static analysis

Snyk Code reports low-severity "path traversal" findings where the `-dir` flag reaches file reads. As in ADR-0015, the flag is the user naming their own repository on their own machine, so these findings are accepted. Paths that come from the lockfile or from HTTP requests are validated as described above.

## Consequences

- Every change is reviewable as a normal commit on its own branch, and nothing runs package scripts.
- Planning needs network access to the registry (or its cache) and the package manager on `PATH`.
- `node_modules` is out of date after apply until the user installs.
- Named catalogs, `overrides`/`resolutions`, and edits to source code are out of scope for now.
