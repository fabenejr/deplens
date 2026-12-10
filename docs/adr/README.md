# Architecture Decision Records

We record significant decisions as ADRs ([Michael Nygard's format](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions)). An ADR is immutable once accepted; to change a decision, add a new ADR that supersedes it.

| # | Title | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted |
| [0002](0002-scope-single-repo-workspaces.md) | Scope v1 to a single repository with workspaces | Accepted |
| [0003](0003-local-cli-with-embedded-web-ui.md) | Local CLI serving an embedded web UI | Accepted |
| [0004](0004-lockfile-adapters-normalized-model.md) | Lockfile adapters over a normalized model (pnpm + npm first) | Accepted |
| [0005](0005-symbol-level-code-references.md) | Symbol-level code references | Accepted |
| [0006](0006-deterministic-impact-set-optional-ai.md) | Deterministic impact set; AI is an optional interpreter | Accepted |
| [0007](0007-write-manifests-only-plan-preview-apply.md) | Write manifests only, through plan → preview → apply | Accepted |
| [0008](0008-byok-pluggable-ai-providers.md) | BYOK, pluggable AI providers (Gemini default) | Accepted |
| [0009](0009-dashboard-first-focused-graph.md) | Problems dashboard first, focused graph on demand | Accepted |
| [0010](0010-simulate-with-package-manager.md) | Simulate changes with the package manager's lockfile-only mode | Accepted |
| [0011](0011-go-backend-typescript-ui.md) | Go backend, TypeScript UI, tree-sitter scanner | Accepted |
| [0012](0012-incremental-milestones.md) | Ship in independently releasable milestones | Accepted |
| [0013](0013-package-instances-as-graph-nodes.md) | Package instances as graph nodes | Accepted |
| [0014](0014-local-server-security-and-embedded-ui.md) | Local server security and embedded UI | Accepted |
| [0015](0015-resolving-code-references.md) | Resolving code references | Accepted |
| [0016](0016-planning-and-applying-changes.md) | Planning and applying changes | Accepted |
| [0017](0017-explaining-changes.md) | Explaining changes: evidence, API diff and cited AI reports | Accepted |
| [0018](0018-ai-providers-and-credentials.md) | AI providers and credentials | Accepted |
| [0019](0019-mcp-server-and-chatgpt-sign-in.md) | MCP server and Sign in with ChatGPT | Accepted |
| [0020](0020-3d-view-of-the-chain-graph.md) | 3D view of the chain graph | Accepted |
| [0021](0021-ai-settings-in-the-web-ui.md) | AI settings in the web UI | Accepted |
| [0022](0022-ecosystems.md) | One interface per packaging ecosystem | Accepted |
| [0023](0023-python-and-uv-lock.md) | Python: reading uv.lock | Accepted |
| [0024](0024-reading-cargo-projects.md) | Reading Cargo projects | Accepted |
| [0025](0025-contract-for-other-clients.md) | A contract for other clients of the local server | Accepted |
| [0026](0026-showing-the-ui-in-the-editor.md) | Showing the UI inside the editor | Accepted |
| [0027](0027-known-vulnerabilities.md) | Known vulnerabilities of installed packages | Accepted |

New ADR: copy [`template.md`](template.md) to the next number.
