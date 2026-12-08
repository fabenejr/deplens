# deplens

[![CI](https://github.com/fabenejr/deplens/actions/workflows/ci.yml/badge.svg)](https://github.com/fabenejr/deplens/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**See why every package is in your Node.js project, where your code uses it, and what changing it would break.**

You declared a few dozen packages. `node_modules` has a thousand. deplens reads your lockfile and your source code and shows the difference, on your machine, in the browser or in the terminal.

![The deplens overview: "You chose 10 packages. 125 more came with them", a square for every installed package, and the list of problems](docs/images/overview.png)

> **Early stage.** No release is published yet, so you [build it from source](#quick-start). See the [roadmap](docs/roadmap.md).

## What it answers

| Your question | In the UI | In the terminal |
|---|---|---|
| How much of this did I choose? | the install map, filtered per workspace | |
| Why is this package here? | the chain graph on the package page | `deplens why react` |
| Where does my code use it? | files, lines and symbols | `deplens refs zod` |
| What is wrong right now? | "Needs attention" | `drift`, `dupes`, `peers`, `undeclared` |
| What happens if I update, remove or replace it? | "Change it", then a preview | `deplens plan update next` |
| What changed between two versions? | "What changes in …" | `deplens explain zod` |

Works with **pnpm** (`pnpm-lock.yaml` 9.x) and **npm** (`package-lock.json` v2 or v3), with or without workspaces, on Windows, macOS and Linux.

## Quick start

You need Go, a C compiler and, for the web UI, Node 22 or newer. [CONTRIBUTING](CONTRIBUTING.md) explains how to get them.

```sh
git clone https://github.com/fabenejr/deplens.git
cd deplens
make ui
./bin/deplens ui -dir path/to/your/project
```

Without `make` (the usual case on Windows), run the same steps in PowerShell:

```powershell
npx -y pnpm@10.34.9 -C web install --frozen-lockfile
npx -y pnpm@10.34.9 -C web build
$env:CGO_ENABLED = "1"
go build -tags embedui -o bin/ ./cmd/deplens
.\bin\deplens.exe ui -dir path\to\your\project
```

The browser opens on a local address with a one-time token. Point `-dir` at the folder that has the lockfile.

If you only want the terminal commands, `go build -o bin/ ./cmd/deplens` is enough and needs no Node.

## The web UI

**The map.** One square for every installed package: the ones your workspaces declare come first, everything that came along follows. Pick a workspace to light up what it installs. Red marks what needs attention.

**Needs attention.** Broken peer requirements, packages imported without being declared, versions that drift between workspaces, deprecations and duplicates.

**A package.** One sentence says whether you asked for it. The graph shows every chain that pulls it in, with each link typed as dependency, dev dependency, peer or optional, followed by the lines of your code that import it.

![The package page for react: which workspaces declare it and the graph of every chain that pulls it in](docs/images/package.png)

Press `/` to search from anywhere. The UI follows your system's light or dark theme.

## Command line

All commands take `-dir <project>` (the current folder by default) and most take `-json`.

```sh
deplens why react          # every chain that pulls react in
deplens refs zod           # every file and line that imports zod, and which symbols
deplens drift              # same package, different versions across workspaces
deplens dupes              # packages installed more than once
deplens peers              # peer dependencies missing or out of range
deplens undeclared         # imports of packages the workspace never declared
deplens scan .             # raw imports of every source file, no lockfile needed
```

```text
$ deplens why react
react@19.1.0
direct dependents (7): @testing-library/react-hooks@8.0.1 [peer], next@15.3.0 [peer], ..., @fixture/web [prod], @fixture/ui [dev]

chains from workspaces:
@fixture/web → react@19.1.0 [prod]
@fixture/web → next@15.3.0 [prod] → react@19.1.0 [peer]
@fixture/web → @testing-library/react-hooks@8.0.1 [dev] → react@19.1.0 [peer]
```

### In CI

`drift`, `dupes`, `peers` and `undeclared` accept `-check`, which exits with status 1 when they find something:

```yaml
- run: deplens drift -check && deplens peers -check && deplens undeclared -check
```

## Change dependencies safely

deplens previews first and writes only when you say so.

```sh
deplens plan update next              # no range given: ^latest from the registry
deplens plan remove lodash
deplens plan replace moment dayjs
deplens plan align zod                # one version across workspaces
deplens plan catalog zod              # move it to the pnpm catalog
deplens plan remove lodash -apply     # commit it on a new branch
```

1. **Preview.** Your own package manager resolves the change in a temporary copy, with install scripts off. You get the file diffs, the version changes, the problems fixed and introduced, and the code that imports what moves.
2. **Apply.** It needs a clean git tree, creates a new branch and commits the manifests and the lockfile with your hooks. Your current branch is not touched.
3. **Install.** That step is yours: deplens never runs `install`, because installing runs package scripts.

The details are in [ADR-0016](docs/adr/0016-planning-and-applying-changes.md).

## Understand an upgrade

```sh
deplens explain zod -no-ai            # installed version to latest: API changes and release notes
deplens explain zod 3.22.4 3.23.8     # between two versions
deplens explain zod 4.0.0 -dry-run    # print what an AI model would receive, send nothing
```

deplens compares the TypeScript declarations of both versions, filtered to the symbols **your code imports**, and collects the changelog entries in between. That part needs no AI.

With an AI provider configured, it can also summarize that evidence. You see the exact text before it is sent, it contains no file paths or source code, and every claim either cites an evidence id (`D1`, `E2`) or is marked as a guess ([ADR-0017](docs/adr/0017-explaining-changes.md)). `GITHUB_TOKEN` is optional and raises GitHub's rate limit.

## AI providers (optional)

```sh
deplens auth login               # pick a provider from a list
deplens auth login openrouter    # sign in through the browser
deplens auth test                # one tiny real request
deplens auth status              # provider, model and where the key is (never the key)
deplens auth logout openrouter   # forget a provider and delete its saved key
```

| Provider | How you authenticate |
|---|---|
| `chatgpt` | browser sign-in, uses your ChatGPT plan, no key ([manage usage](https://chatgpt.com/settings/usage)) |
| `openrouter` | browser sign-in, gives access to many models |
| `gemini`, `openai` | create a key on the page that opens and paste it (it stays hidden) |
| `anthropic` | paste a key, or press Enter and use `ant auth login` |
| `ollama` | nothing, it runs locally: `-model <name>`, and start it with `OLLAMA_CONTEXT_LENGTH=32000` |
| `compatible` | any OpenAI-compatible server: `-base-url` and `-model` |

Keys are kept in your system's keychain. `GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and `OPENROUTER_API_KEY` also work and win over saved keys. `-provider` and `-model` on `ui` and `explain` override the saved choice. Nothing about the provider is read from the project being analyzed ([ADR-0018](docs/adr/0018-ai-providers-and-credentials.md)).

## Use it from your AI assistant (MCP)

`deplens mcp` lets Claude Code, Claude Desktop, Codex, Gemini CLI, Cursor, VS Code and other MCP clients ask about your dependencies with their own sign-in, so deplens needs no key.

For Claude Code:

```sh
claude mcp add deplens -- /path/to/deplens mcp -dir /path/to/project
```

For apps configured with JSON:

```json
{ "mcpServers": { "deplens": { "command": "/path/to/deplens", "args": ["mcp", "-dir", "/path/to/project"] } } }
```

Then ask, for example, "what would upgrading zod to 4 break here?". The tools (`why`, `find_references`, `check_problems`, `explain_upgrade`) only read ([ADR-0019](docs/adr/0019-mcp-server-and-chatgpt-sign-in.md)).

## What leaves your machine

| When you | What goes out |
|---|---|
| open the UI or run `why`, `refs`, `drift`, `dupes`, `peers`, `undeclared` | nothing |
| preview a change | your package manager talks to your registry, as it always does |
| use `explain` | package downloads from the registry and release notes from GitHub |
| ask for an AI summary | the text you were shown: no file paths, no source code |
| connect an assistant through MCP | tool results, **including the file paths** that import a package, go to the assistant's provider |

The UI listens on `127.0.0.1` only and every request needs the token from the printed address ([ADR-0014](docs/adr/0014-local-server-security-and-embedded-ui.md)).

## Not supported yet

- Yarn and Bun lockfiles.
- Finding declared dependencies that nothing uses.
- `overrides`, `resolutions` and named pnpm catalogs.
- In `explain`: private registries that require authentication, `@types/*` packages and subpath exports.

## Documentation

- [Design](docs/design.md)
- [Architecture decisions](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
