# deplens

[![CI](https://github.com/fabenejr/deplens/actions/workflows/ci.yml/badge.svg)](https://github.com/fabenejr/deplens/actions/workflows/ci.yml)
[![CodeQL](https://github.com/fabenejr/deplens/actions/workflows/codeql.yml/badge.svg)](https://github.com/fabenejr/deplens/actions/workflows/codeql.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Sponsor](https://img.shields.io/badge/sponsor-GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white)](https://github.com/sponsors/fabenejr)

[![Node.js: pnpm and npm](https://img.shields.io/badge/Node.js-pnpm%20%7C%20npm-5FA04E?logo=nodedotjs&logoColor=white)](#ecosystems)
[![Python: uv](https://img.shields.io/badge/Python-uv-3776AB?logo=python&logoColor=white)](#ecosystems)
[![Rust: Cargo](https://img.shields.io/badge/Rust-Cargo-000000?logo=rust&logoColor=white)](#ecosystems)

**See why every package is in your project, where your code uses it, and what changing it would break.**

You declared a few dozen packages. Your lockfile installs a thousand. deplens reads your lockfile (and, in Node.js projects, your source code) and shows the difference, on your machine, in the browser or in the terminal.

<p align="center">
  <a href="#the-chain-graph-in-2d-3d-and-full-screen"><img src="docs/images/graph-3d.gif" width="960" alt="The 3D chain graph turning, then lighting up the paths that go through next on the way to react"></a>
</p>

<p align="center"><strong>Why is react installed?</strong> Turn the graph, point at a name and follow its path.</p>

> **Version 0.3.0, early stage.** [Download it](#install) or build it from source. See the [changelog](CHANGELOG.md) and the [roadmap](docs/roadmap.md).

**Contents:** [Features](#features) · [Ecosystems](#ecosystems) · [Install](#install) · [How to use it](#how-to-use-it) · [The web UI](#the-web-ui) · [Command line](#command-line) · [AI (optional)](#ai-optional) · [How it works](#how-it-works) · [Privacy](#what-leaves-your-machine)

## Features

| Your question | In the UI | In the terminal |
|---|---|---|
| How much of this did I choose? | the install map, filtered per workspace | |
| Why is this package here? | the chain graph, in 2D or 3D | `deplens why react` |
| Where does my code use it? | files, lines and symbols | `deplens refs zod` |
| What is wrong right now? | "Needs attention" | `drift`, `dupes`, `peers`, `undeclared` |
| Which installed versions have known vulnerabilities? | "Vulnerable packages" | `deplens vulns` |
| What happens if I update, remove or replace it? | "Change it", then a preview | `deplens plan update zod` |
| What changed between two versions? | "What changes in …" | `deplens explain zod` |
| Can my AI assistant ask these? | | `deplens mcp` |

The examples in this table are for Node.js. Not every question can be answered for every language yet.

## Ecosystems

| | ![Node.js](https://img.shields.io/badge/-Node.js-5FA04E?logo=nodedotjs&logoColor=white) | ![Python](https://img.shields.io/badge/-Python-3776AB?logo=python&logoColor=white) | ![Rust](https://img.shields.io/badge/-Rust-000000?logo=rust&logoColor=white) |
|---|---|---|---|
| Reads | `pnpm-lock.yaml` 9.x, `package-lock.json` v2 and v3 | `uv.lock` | `Cargo.lock` and `Cargo.toml` |
| `-ecosystem` | `node` | `python` | `rust` |
| `why`, `drift`, `dupes`, web UI, MCP | yes | yes | yes |
| `vulns` (known vulnerabilities) | yes | yes | yes |
| `peers` | yes | no such thing | no such thing |
| `refs`, `undeclared`, `scan` | yes | not yet | not yet |
| `plan` (preview and apply a change) | yes | not yet | not yet |
| `explain` an upgrade | yes | not yet | not yet |

All three work with or without workspaces, on Windows, macOS and Linux. **Python and Rust support only reads** for now: nothing is written, and neither uv nor Cargo is needed or run. Details in [ADR-0023](docs/adr/0023-python-and-uv-lock.md) (Python) and [ADR-0024](docs/adr/0024-reading-cargo-projects.md) (Rust).

## Install

### Download a binary

Each file on the [Releases](https://github.com/fabenejr/deplens/releases) page is one program with the web UI inside. You need no Go, C compiler or Node. You can also [build from source](#build-from-source).

| Your system | File |
|---|---|
| Linux x64 / arm64 | `deplens_linux_amd64.tar.gz` / `deplens_linux_arm64.tar.gz` |
| macOS 13 or newer, Apple silicon / Intel | `deplens_darwin_arm64.tar.gz` / `deplens_darwin_amd64.tar.gz` |
| Windows x64 | `deplens_windows_amd64.zip` |

On Linux and macOS, with the file name for your system:

```sh
curl -fsSLO https://github.com/fabenejr/deplens/releases/latest/download/deplens_linux_amd64.tar.gz
tar -xzf deplens_linux_amd64.tar.gz
sudo install deplens_linux_amd64/deplens /usr/local/bin/deplens
```

On Windows, in PowerShell:

```powershell
Invoke-WebRequest https://github.com/fabenejr/deplens/releases/latest/download/deplens_windows_amd64.zip -OutFile deplens.zip
Expand-Archive deplens.zip -DestinationPath .
```

Then add the `deplens_windows_amd64` folder to your `PATH`.

Each release has a `checksums.txt`, and the [GitHub CLI](https://cli.github.com/) can confirm that a file was built by this repository:

```sh
gh attestation verify deplens_linux_amd64.tar.gz -R fabenejr/deplens
```

The binaries are not code-signed. If you download with a browser, Windows may ask you to confirm the first run, and macOS blocks it until you run `xattr -d com.apple.quarantine deplens`.

### Build from source

You need Go, a C compiler and, for the web UI, Node 22 or newer. [CONTRIBUTING](CONTRIBUTING.md) explains how to get them.

```sh
git clone https://github.com/fabenejr/deplens.git
cd deplens
make ui
```

Without `make` (the usual case on Windows), run the same steps in PowerShell:

```powershell
npx -y pnpm@10.34.9 -C web install --frozen-lockfile
npx -y pnpm@10.34.9 -C web build
$env:CGO_ENABLED = "1"
go build -tags embedui -o bin/ ./cmd/deplens
```

The result is one program, `bin/deplens` (`bin\deplens.exe` on Windows). Add `bin` to your `PATH`, or call it by its full path where this page says `deplens`.

If you only want the terminal commands, `go build -o bin/ ./cmd/deplens` is enough and needs no Node.

## How to use it

1. **Open your project.** Point `-dir` at the folder that has the lockfile (`pnpm-lock.yaml`, `package-lock.json`, `uv.lock` or `Cargo.lock`). Without `-dir`, deplens uses the current folder.

   ```sh
   deplens ui -dir path/to/your/project
   ```

   ```text
   scanned 5 source file(s) with imports in 0s
   deplens is serving path/to/your/project (pnpm, 139 nodes)
   open: http://127.0.0.1:PORT/#token=…
   press Ctrl+C to stop
   ```

2. **Read the overview.** The map shows how much you declared and how much came along. "Needs attention" lists what is broken or inconsistent.
3. **Open a package.** Click a square or a finding, or press `/` and type a name. You see why it is installed and, in Node.js projects, which lines of your code import it.
4. **Preview a change** (Node.js). Choose update, remove, replace or align. Nothing is written until you apply it.
5. **Apply it, then install.** deplens commits the change on a new git branch. Running `install` is up to you.

`deplens` with no command is the same as `deplens ui`. The `ui` command also takes `-port`, `-no-open` (don't open the browser), `-no-code` (skip reading your source files), `-embed` (let the VS Code editor show the UI in a panel), `-provider` and `-model`. When the lockfile changes, the next request sees it; reload the page to show it. Programs that start deplens use `-json`, described in [ADR-0025](docs/adr/0025-contract-for-other-clients.md).

## The web UI

### Overview

![The deplens overview: "You chose 10 packages. 125 more came with them", a square for every installed package, and the list of problems](docs/images/overview.png)

One square for every installed package: the ones your workspaces declare come first, everything that came along follows. Pick a workspace to light up what it installs. Red marks what needs attention: broken peer requirements, packages imported without being declared, versions that drift between workspaces, deprecations and duplicates.

### A package

One sentence says whether you asked for it. The graph shows every chain that pulls it in, with each link typed: dependency, dev dependency or optional, plus peer in Node.js and build in Rust.

![The package page for react: which workspaces declare it and the graph of every chain that pulls it in](docs/images/package.png)

### The chain graph, in 2D, 3D and full screen

- **Follow a path:** point at a name and everything that is not on its chains fades out.
- **Filter:** switch each type of link on and off.
- **Move around:** click a package to open it.
- **3D:** drag to turn, scroll to zoom. Moving dots show the direction from your workspace to the package.
- **Full screen:** for large graphs. Press `Esc` to leave.

Workspaces are spheres, packages are cubes and the one you opened is the red diamond, as in the animation at the top of this page.

Motion stops if your system asks for reduced motion. The UI follows your system's light or dark theme.

### AI settings

**AI settings** in the top bar sets up who writes the optional summaries: pick a provider and model, paste a key or sign in through the browser, then test it or sign out. It takes effect at once, and the page says when `-provider`, `-model` or an environment variable wins over what you saved ([ADR-0021](docs/adr/0021-ai-settings-in-the-web-ui.md)).

### Previewing a change

Your package manager resolves the change in a temporary copy. You see the file diffs, the versions that move, the problems fixed or introduced and the code that imports what changes.

![The preview of updating zod: changed files, version changes and the code that imports zod](docs/images/plan.png)

## Command line

Commands that read your project take `-dir <project>`, and the ones that print a report take `-json`. The [ecosystem](#ecosystems) is detected from the lockfile; `-ecosystem node`, `python` or `rust` names it. A folder with lockfiles of more than one is read one ecosystem at a time, and deplens says which:

```text
$ deplens drift
deplens: found lockfiles of rust, python; reading rust (choose with -ecosystem)
…

$ deplens drift -ecosystem python
typing-extensions  (4.12.2 ≠ 4.16.0)
…
```

| Command | What it does |
|---|---|
| `deplens ui` | open the web UI |
| `deplens why <pkg>[@version]` | every chain that pulls a package in |
| `deplens refs <pkg>` | every file and line that imports it, and which symbols |
| `deplens drift` | same package, different versions across workspaces |
| `deplens dupes` | packages installed more than once |
| `deplens peers` | peer dependencies missing or out of range |
| `deplens undeclared` | imports of packages the workspace never declared |
| `deplens vulns` | installed versions with known vulnerabilities, and the version that fixes them |
| `deplens plan <operation>` | preview or apply a change |
| `deplens explain <pkg> [from] <to>` | what changed between two versions |
| `deplens auth` | choose an AI provider |
| `deplens mcp` | serve these answers to AI assistants |
| `deplens scan [dir]` | raw imports of every source file, no lockfile needed |
| `deplens version` | print the version |

### Examples

These are real outputs from the small test projects in this repository, shortened where marked with `…`. You can run them from a clone with `-dir internal/lockfile/pnpm/testdata/workspace`, `-dir internal/lockfile/uv/testdata/workspace` or `-dir internal/lockfile/cargo/testdata/workspace`.

#### Node.js (a pnpm monorepo)

**Why is react here?**

```text
$ deplens why react
react@19.1.0
direct dependents (7): @testing-library/react-hooks@8.0.1 [peer], next@15.3.0 [peer], …, @fixture/web [prod], @fixture/ui [dev]

chains from workspaces:
@fixture/web → react@19.1.0 [prod]
@fixture/ui → react@19.1.0 [dev]
@fixture/web → @testing-library/react-hooks@8.0.1 [dev] → react@19.1.0 [peer]
@fixture/web → next@15.3.0 [prod] → react@19.1.0 [peer]
…
```

**Where do I use zod?**

```text
$ deplens refs zod
zod: 2 import(s) in 2 file(s)
symbols: z (2)

apps/api/src/server.js  (@fixture/api)
     2  zod  z  [cjs]

apps/web/src/page.tsx  (@fixture/web)
     3  zod  z
```

**What is installed twice, and which peers are broken?**

```text
$ deplens dupes
encodeurl                                1.0.4, 2.0.3
ms                                       2.0.0, 2.1.3
zod                                      3.23.8, 3.24.1

3 duplicated package(s); ×N = peer-dependency instances. Use 'deplens why <pkg>' for chains.

$ deplens peers
INVALID @testing-library/react-hooks@8.0.1: needs react ^16.9.0 || ^17.0.0, found 19.1.0
  required by: @fixture/web
INVALID @testing-library/react-hooks@8.0.1: needs react-dom ^16.9.0 || ^17.0.0, found 19.1.0 (optional peer)
  required by: @fixture/web

2 peer problem(s)
```

**What does my code import without declaring?**

```text
$ deplens undeclared
@fixture/web             clsx                             installed elsewhere, works only if hoisted, 1 file(s), first at apps/web/src/page.tsx:7
@fixture/web             left-pad                         not installed, 1 file(s), first at apps/web/src/page.tsx:9

2 undeclared import(s): add them to the workspace's package.json
```

#### Python (a uv workspace)

Names are matched as PyPI does, so `PyYAML` finds `pyyaml`. A dependency that belongs to an extra appears only under those who ask for it, as in `uv tree`: `fixture-worker` uses `fixture-core` too, but not its extra.

```text
$ deplens why socksio
socksio@1.0.0
direct dependents (1): httpx@0.29.0 [optional]

chains from workspaces:
fixture-core → httpx@0.29.0 [optional] → socksio@1.0.0 [optional]
fixture-web → fixture-core [prod] → httpx@0.29.0 [optional] → socksio@1.0.0 [optional]

$ deplens drift
typing-extensions  (4.12.2 ≠ 4.16.0)
  fixture-web                  4.12.2       ==4.12.2  [prod]
  fixture-worker               4.16.0       >=4.13  [prod]

1 package(s) with drift

$ deplens dupes
anyio                                    4.14.2, 4.16.0
networkx                                 3.3, 3.7
typing-extensions                        4.12.2, 4.16.0

3 duplicated package(s); Use 'deplens why <pkg>' for chains.
An environment holds one version of a package: several versions in uv.lock are for different platforms, Python versions, or extras and groups that cannot be installed together.
```

#### Rust (a Cargo workspace)

Renamed dependencies and build dependencies are shown as such.

```text
$ deplens why log
log@0.3.9
log@0.4.22
direct dependents (4): codegen@0.1.0 [prod], testkit@0.2.0 [prod], app [prod], engine [prod]

chains from workspaces:
app → old_log (alias of log@0.3.9) [prod]
app → log@0.4.22 [prod]
engine → log@0.4.22 [prod]
app → codegen@0.1.0 [build] → log@0.3.9 [prod]
…

$ deplens drift
log  (0.3.9 ≠ 0.4.22)
  app                          0.4.22       0.4  [prod]
  app                          0.3.9        0.3  [prod]
  engine                       0.4.22       0.4  [prod]

1 package(s) with drift
```

What a language cannot answer yet says so:

```text
$ deplens plan remove log
deplens: plan: not available for Rust projects
```

### In CI

`drift`, `dupes`, `peers` and `undeclared` accept `-check`, which exits with status 1 when they find something. In Python and Rust projects use `drift` and `dupes`:

```yaml
- run: deplens drift -check && deplens peers -check && deplens undeclared -check
```

### Known vulnerabilities

deplens looks up every installed version in [OSV.dev](https://osv.dev), which needs no account, and shows the advisories, the first version that fixes them, the workspaces that use the package and who brings it in. Answers are cached for 6 hours; offline, deplens uses the cache and says which packages it could not check.

```text
$ deplens vulns
lodash@4.17.20  [high]  fixed in 4.18.0
  - high GHSA-35jh-r3h4-6jhm (CVE-2021-23337): Command Injection in lodash
  …
  used by: app
path-to-regexp@0.1.7  [high]  fixed in 0.1.13
  …
  brought in by: express
```

With `-vuln-source snyk`, deplens runs your own signed-in [Snyk CLI](https://docs.snyk.io/snyk-cli) (`snyk test --json`) instead; `auto` uses Snyk when it is signed in and OSV.dev otherwise (always OSV.dev for Rust, which the Snyk CLI does not read); `off` turns the lookup off. `snyk test` may run the project's build tools, so use it only on projects you trust. With `-check`, `deplens vulns` also fails when the check was incomplete. The same flag works for `deplens ui`, `explain` and `mcp`. For code scanning, use Snyk's own editor extension: deplens only covers dependencies. In the web UI, a vulnerable direct dependency offers a plan that updates it to the fixed version, and explaining that upgrade tells the AI which advisories it fixes ([ADR-0027](docs/adr/0027-known-vulnerabilities.md)).

### Change dependencies safely

For Node.js projects. deplens previews first and writes only when you say so.

```sh
deplens plan update next              # no range given: ^latest from the registry
deplens plan remove lodash
deplens plan replace moment dayjs
deplens plan align zod                # one version across workspaces
deplens plan catalog zod              # move it to the pnpm catalog
deplens plan remove lodash -apply     # commit it on a new branch
```

Add `-workspace <names>` to limit a change to some workspaces.

```text
$ deplens plan update zod
Resolving with pnpm in a temporary copy...

Update zod to ^4.6.7

Files
  apps/api/package.json  +1 -1
  apps/web/package.json  +1 -1
  pnpm-lock.yaml  +7 -7  (generated by pnpm)
…
Installed versions
  zod                              3.24.1 -> 4.6.7

Code that imports what changes
  zod in @fixture/api: 1 file(s)
    uses z
    apps/api/src/server.js:2
…
Nothing was written. Run again with -apply to commit this on a new branch.
```

Preview runs your package manager with install scripts off, so it must be installed and working. Apply needs a clean git tree, creates a new branch and commits the manifests and the lockfile with your hooks. Your current branch is not touched. deplens never runs `install`, because installing runs package scripts. Details in [ADR-0016](docs/adr/0016-planning-and-applying-changes.md).

### Understand an upgrade

For Node.js projects.

```sh
deplens explain zod -no-ai            # installed version to latest: API changes and release notes
deplens explain zod 3.22.4 3.23.8     # between two versions
deplens explain zod 4.0.0 -dry-run    # print what an AI model would receive, send nothing
```

deplens compares the TypeScript declarations of both versions, filtered to the symbols **your code imports**, and collects the changelog entries in between. That part needs no AI. `GITHUB_TOKEN` is optional and raises GitHub's rate limit.

## AI (optional)

Everything above works without AI. With a provider configured, deplens can also summarize the evidence of an upgrade. You see the exact text before it is sent, it contains no file paths or source code, and every claim either cites an evidence id (`D1`, `E2`) or is marked as a guess ([ADR-0017](docs/adr/0017-explaining-changes.md)).

Set a provider up in the [AI settings](#ai-settings) of the web UI, or in the terminal:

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

### Use it from your AI assistant (MCP)

`deplens mcp` lets Claude Code, Claude Desktop, Codex, Gemini CLI, Cursor, VS Code and other MCP clients ask about your dependencies with their own sign-in, so deplens needs no key.

For Claude Code:

```sh
claude mcp add deplens -- /path/to/deplens mcp -dir /path/to/project
```

For apps configured with JSON:

```json
{ "mcpServers": { "deplens": { "command": "/path/to/deplens", "args": ["mcp", "-dir", "/path/to/project"] } } }
```

Then ask, for example, "what would upgrading zod to 4 break here?". The tools only read: `why` and `check_problems` (including `vulnerable`) everywhere, plus `find_references` and `explain_upgrade` in Node.js projects ([ADR-0019](docs/adr/0019-mcp-server-and-chatgpt-sign-in.md)).

## How it works

```mermaid
flowchart LR
    lock["Lockfile<br/>pnpm, npm, uv or Cargo"] --> graphm["Dependency graph<br/>typed links"]
    src["Your source files<br/>JavaScript and TypeScript"] --> scan["Scanner<br/>imports and symbols"]
    graphm --> core["Queries<br/>why, drift, dupes, peers, refs"]
    scan --> core
    core --> cli["Terminal"]
    core --> ui["Local web UI"]
    core --> mcp["MCP server"]
    core --> plan["Planner<br/>your package manager, temporary copy"]
    plan --> branch["New git branch"]
    core --> explain["Explain<br/>type and changelog diffs"]
    explain -. "only if you ask" .-> ai["AI provider"]
```

1. **Read the lockfile.** One adapter per format turns it into the same graph: workspaces, packages and links marked as dependency, dev, peer, optional or build. Nothing is installed or resolved again.
2. **Read your code** (Node.js). A [tree-sitter](https://tree-sitter.github.io/) scanner finds `import`, `require` and dynamic imports with the symbols they use, and matches them to the graph.
3. **Answer.** The terminal, the web UI and the MCP server ask the same queries, so they agree.
4. **Simulate changes** (Node.js). Instead of guessing how versions resolve, deplens edits a temporary copy and lets your package manager do it ([ADR-0010](docs/adr/0010-simulate-with-package-manager.md)).
5. **Explain upgrades** (Node.js). It downloads both versions from the registry, compares their type declarations and gathers release notes. AI only reads that evidence ([ADR-0006](docs/adr/0006-deterministic-impact-set-optional-ai.md)).

It is a single Go program with the React interface embedded in it. The code layout is in the [design document](docs/design.md).

## What leaves your machine

| When you | What goes out |
|---|---|
| run `why`, `refs`, `drift`, `dupes`, `peers`, `undeclared` | nothing |
| open the UI, or run `vulns` | installed package names and versions go to OSV.dev (or to Snyk through your Snyk CLI with `-vuln-source snyk`); never your code. `-vuln-source off` stops it |
| preview a change | your package manager talks to your registry, as it always does |
| use `explain` | package downloads from the registry and release notes from GitHub |
| ask for an AI summary | the text you were shown: no file paths, no source code |
| connect an assistant through MCP | tool results, **including the file paths** that import a package, go to the assistant's provider |

The UI listens on `127.0.0.1` only and every request needs the token from the printed address ([ADR-0014](docs/adr/0014-local-server-security-and-embedded-ui.md)).

## Not supported yet

- Yarn and Bun lockfiles.
- In Python and Rust projects: code references (`refs`, `undeclared`, `scan`), `plan` and `explain`.
- `poetry.lock`, `requirements.txt` and Cargo projects without a committed `Cargo.lock`.
- Other ecosystems.
- Finding declared dependencies that nothing uses.
- `overrides`, `resolutions` and named pnpm catalogs.
- In `explain`: private registries that require authentication, `@types/*` packages and subpath exports.

## Documentation

- [Changelog](CHANGELOG.md)
- [Design](docs/design.md)
- [Architecture decisions](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)
- [Code of conduct](CODE_OF_CONDUCT.md)
- [Security policy](SECURITY.md)

## Support the project

deplens is free and open source. If it saves you time, you can [sponsor its development](https://github.com/sponsors/fabenejr). Stars, bug reports and pull requests help too.

## License

[MIT](LICENSE)
