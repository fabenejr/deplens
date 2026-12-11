# Changelog

All notable changes to deplens are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## Unreleased

## 0.3.0 - 2026-12-10

### Added

- `deplens ui -embed` lets the VS Code editor show the web UI in a panel; other pages still cannot frame it, and links that open a new tab are handed to the editor ([ADR-0026](docs/adr/0026-showing-the-ui-in-the-editor.md)).
- Known vulnerabilities of installed packages, from OSV.dev by default (no account) or from your signed-in Snyk CLI with `-vuln-source snyk`. Only package names and versions are sent. The web UI shows "Vulnerable packages" with the advisories, the fixed version, the workspaces that use each package and a plan to update it; `deplens vulns` prints them and takes `-check`; the MCP tool `check_problems` takes `vulnerable`; and explaining an upgrade says whether it fixes them ([ADR-0027](docs/adr/0027-known-vulnerabilities.md)).
- `GET /api/vulnerabilities`, `Overview.counts.vulnerable`, `Overview.vulnerabilities` and `Evidence.advisories` in the API, without a new API version.

### Changed

- `ui`, `vulns`, `explain` and `mcp` now look up the names and versions of installed packages, private ones included, in OSV.dev by default; `-vuln-source off` stops it.
- Package managers, git and the Snyk CLI no longer receive the AI provider keys from the environment.

## 0.2.0 - 2026-12-08

### Added

- For editor extensions and other programs: `deplens ui -json` prints the address, session token and API version as one JSON line, `GET /api/version` reports the API version, and releases carry the API types as `deplens_api_types.ts` ([ADR-0025](docs/adr/0025-contract-for-other-clients.md)).

### Changed

- The web UI server reads the lockfile again when it changes, not only after applying a plan.

## 0.1.0 - 2026-12-08

The first published release.

### Added

- Prebuilt binaries with the web UI for Linux (x64 and arm64), macOS (Apple silicon and Intel) and Windows (x64), with checksums and build provenance.
- Python projects with `uv.lock`, workspaces included: `why`, `drift`, `dupes`, the web UI and the MCP server. uv is not run ([ADR-0023](docs/adr/0023-python-and-uv-lock.md)).
- Rust projects: `Cargo.lock` and `Cargo.toml`, with workspaces and renamed dependencies, in `why`, `drift`, `dupes`, the web UI and the MCP server. Cargo is not run ([ADR-0024](docs/adr/0024-reading-cargo-projects.md)).
- AI settings in the web UI: choose a provider and model, save a key, sign in through the browser, test and sign out, without restarting.
- `-ecosystem` flag; the ecosystem is detected from the lockfile when it is not given. They are `node`, `rust` and `python`.

### Changed

- The core no longer assumes Node.js: lockfiles, versions, code scanning, planning and explaining sit behind an ecosystem interface ([ADR-0022](docs/adr/0022-ecosystems.md)). `/api/overview` reports the ecosystem and its capabilities.

### Fixed

- A provider error that echoed the API key could keep part of it when the message was shortened.

## 0.0.1

First version. Not published as a release yet: build it from source.

### Added

- pnpm (`pnpm-lock.yaml` 9.x) and npm (`package-lock.json` v2 and v3) lockfiles, with workspaces.
- Terminal commands: `why`, `refs`, `drift`, `dupes`, `peers`, `undeclared` (with `-check` for CI) and `scan`.
- Web UI: install map, list of findings, package page with the chain graph in 2D or 3D and full screen, with path highlighting.
- `plan`: preview an update, removal, replacement, alignment or catalog move, and apply it on a new git branch.
- `explain`: changes in type declarations and changelogs between two versions, with an optional AI summary that cites its evidence.
- `auth`: Gemini, Anthropic, OpenAI, ChatGPT sign-in, OpenRouter, Ollama and OpenAI-compatible servers.
- `mcp`: read-only tools for AI assistants.
