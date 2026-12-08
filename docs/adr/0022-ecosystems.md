# 0022. One interface per packaging ecosystem

- Status: Accepted
- Date: 2026-12-08
- Amends: [0002](0002-scope-single-repo-workspaces.md), [0004](0004-lockfile-adapters-normalized-model.md)

## Context

deplens is to read Python and Rust projects too. Node.js assumptions were spread through the core: the health checks compared versions as npm does, the planner edited `package.json`, the scanner and reference resolver knew only JavaScript and `tsconfig.json`, the evidence for an upgrade came from the npm registry and `.d.ts` files, and the CLI, the MCP server and the web UI said so in their texts.

ADR-0002 also scoped v1 to npm and pnpm workspaces. Its point was one repository whose lockfile is the source of truth, not the language.

## Decision

### Scope

The scope of ADR-0002 stays: one repository, with or without workspaces, local and deterministic, the lockfile as the source of truth. It is no longer limited to Node.js. A **run handles one ecosystem**: it is detected from the lockfile, or named with `-ecosystem`. When a repository has lockfiles of several, the first in a fixed order is read and deplens says so. One graph never mixes ecosystems.

### The interface

`internal/ecosystem.Ecosystem` is what an ecosystem provides:

| Part | Contract |
|---|---|
| lockfile | `Detect`, `Load` into `model.Graph` |
| versions | `model.Versions`, carried by the graph |
| code | `ecosystem.Code`: scan sources (`scanner.Parser`) and resolve imports (`refs.Rules`) |
| planning | `planner.Backend`: snapshot, edit manifests, resolve with the package manager |
| explaining | `explain.Sources`: a registry, changelog sources and, optionally, an API reader |

The shared parts stay shared: the graph and its queries, the source walker, the reference index, the plan, apply and diff logic, the evidence and reports, and the server. Node.js is the first implementation, in `internal/ecosystem/node` and the packages it composes.

### Capabilities

An ecosystem declares what it has (peer dependencies, code references, planning, explaining, API comparison, and the plan operations of a package manager). A part it lacks is `nil`. The CLI refuses those commands with a clear message, the MCP server offers no tool for them, and `/api/overview` carries the capabilities so the web UI leaves them out.

## Consequences

- A new ecosystem is a package implementing the interface and one entry in `internal/cli`. `internal/graph` and `internal/server` do not change.
- The behaviour for Node.js is unchanged.
- The changelog reader still orders versions as semantic versioning does. An ecosystem with another scheme has to generalize it.
- The HTTP API gained `ecosystem` and `capabilities`, and the `kind` of a code reference is a free string, since each language has its own forms of import.
- Repositories that mix languages are read one run per ecosystem. Showing them together would need its own ADR.
