# 0015. Resolving code references

- Status: Accepted
- Date: 2026-12-07

## Context

[ADR-0005](0005-symbol-level-code-references.md) decided to show which files import a package and which symbols they use. The scanner only sees specifiers such as `react`, `@/lib/cn` or `next/link`. To attach an import to a node of the graph, deplens has to decide which workspace owns the file, which installed instance the specifier means, and when a bare-looking specifier is really the project's own code. Getting this wrong produces either missing references or noisy "problems".

## Decision

A file belongs to the deepest workspace whose folder contains it; files outside every workspace belong to the root. An import of package `P` from workspace `W` resolves, in order:

1. to `W` itself when `P` is `W`'s own name (self-reference, ignored);
2. through `W`'s declared dependencies, by the name `W` uses (aliases included), to the exact instance the lockfile resolved for `W`;
3. for `import type`, through `@types/P` when only that is declared;
4. to the framework that provides it for a small, explicit list (`server-only` and `client-only` resolve to `next`);
5. to nothing when `W`'s `tsconfig*.json` or `jsconfig*.json` (following `extends`) maps it with `paths` or `baseUrl`: it is `W`'s own code;
6. through the root workspace's declared dependencies, marked "declared only at the root";
7. otherwise it is **undeclared**: a problem, split into "installed for another package, works only if hoisted" and "not installed".

Unused declared dependencies are not reported yet: tools, config files and scripts use packages without importing them, so the signal would be mostly noise until layer 3 heuristics exist.

The scanner walks the tree itself and honours `.gitignore` files (and `.git/info/exclude`) with its own matcher instead of running `git ls-files`: running git inside an untrusted repository can execute commands from its config (`core.fsmonitor`), and the walk must also work outside git. Files are parsed in parallel, one tree-sitter parser per worker.

For npm, which records an installed folder tree rather than resolutions, the adapter resolves each dependency the way Node.js does (the dependent's `node_modules`, then each parent folder's). One `name@version` installed in several folders is one node.

## Consequences

- References point at exact installed versions, so focus mode can show which files use which copy, and M4 can tell which files an upgrade touches.
- Bundler-only aliases (Vite `resolve.alias`, webpack) are not read. Names that cannot be npm packages (`~/x`, `$lib/x`, `@/x`) are never treated as packages; other bundler aliases may show up as undeclared imports.
- Reading the folder given by `-dir` is the tool's purpose; static analysers flag this flow as path traversal, which does not apply to a local CLI that reads only what its user points it at.
