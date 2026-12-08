# deplens

**See, explain and safely change the dependencies of your Node.js monorepo.**

> ⚠️ Early stage — milestones **M0–M5** done. No release published yet: build from source. See the [roadmap](docs/roadmap.md).

In a monorepo it is hard to tell whether a package is a direct, dev, peer or transitive dependency, *why* it is in the tree, where your code uses it, and what breaks if you update, remove or replace it. deplens answers those questions locally:

- **Problems dashboard** — version drift across workspaces, duplicates, unmet peers, outdated packages.
- **Focus mode** — click a package to see every path that pulls it in, its dependencies, and the files and symbols of *your* code that use it, with edges typed as `prod`, `dev`, `peer` or `optional`.
- **Plan → preview → apply** — update, remove, align versions or move them to a pnpm catalog, simulated with your own package manager before anything is written.
- **Optional AI** (bring your own key) — reads changelogs against the symbols you actually use and cites its sources.

Runs as a single local binary (`npx deplens`) with a web UI; nothing leaves your machine unless you enable AI.

## Status

| Milestone | Scope | State |
|---|---|---|
| M0 | tree-sitter import/symbol scanner spike | ✅ done |
| M1 | pnpm lockfile + headless CLI (`why`, `drift`, `dupes`, `peers`) | ✅ done |
| M2 | Web UI: dashboard + focus mode | ✅ done |
| M3 | Code references in the graph + npm lockfile | ✅ done |
| M4 | Planner: simulate, apply, align, catalogs | ✅ done |
| M5 | AI impact reports (Gemini first, pluggable) | ✅ done |

## Try it (build from source)

Requires Go and a C compiler (see [CONTRIBUTING](CONTRIBUTING.md)). Works on pnpm (`pnpm-lock.yaml` 9.x, pnpm 9+) and npm (`package-lock.json` v2/v3, npm 7+) projects, with or without workspaces.

```sh
make ui                                       # builds the web UI (Node 22+) and the binary with it embedded
./bin/deplens -dir path/to/repo               # opens the UI: problems first, then click any package

go build -o bin/ ./cmd/deplens                # CLI only, no Node needed

./bin/deplens why react -dir path/to/repo     # every chain that pulls react in, typed prod/dev/peer/optional
./bin/deplens drift -dir path/to/repo         # same package, different versions across workspaces
./bin/deplens dupes -dir path/to/repo         # packages installed more than once (versions or peer variants)
./bin/deplens peers -dir path/to/repo         # peer dependencies missing or out of range
./bin/deplens refs zod -dir path/to/repo      # every file and line that imports zod, and which symbols
./bin/deplens undeclared -dir path/to/repo    # imports of packages the workspace never declared
./bin/deplens scan path/to/repo               # raw imports of every source file (no lockfile needed)

./bin/deplens plan align zod -dir path/to/repo         # preview: diffs, version changes, problems fixed/introduced, code impact
./bin/deplens plan update next -dir path/to/repo       # no range: ^latest from the registry
./bin/deplens plan remove lodash -apply -dir path/to/repo  # commit it on a new branch deplens/remove-lodash-…
```

`plan` resolves the change with your package manager (`--lockfile-only`, scripts off) in a temporary copy, so nothing in the repository changes until you apply. Applying needs a clean git tree, creates a new branch and commits the manifests and the lockfile with your hooks. It never runs `install`: do that yourself afterwards ([ADR-0016](docs/adr/0016-planning-and-applying-changes.md)). The same flow is in the UI: open a package and use "Change it", or Align a drifting package from the dashboard.

### What changes in a version

```sh
./bin/deplens explain zod -no-ai -dir path/to/repo          # installed zod → latest: API diff of what you import + release notes
./bin/deplens explain zod 3.22.4 3.23.8 -dry-run            # print exactly what would be sent to the AI model, send nothing
GEMINI_API_KEY=… ./bin/deplens explain zod 4.0.0 -dir path/to/repo   # adds a summary whose claims cite the evidence
```

deplens compares the TypeScript declarations of both versions (filtered to the symbols your code imports) and collects changelog entries from the package, its GitHub Releases or its repository. That needs no AI. With your own Gemini key (`GEMINI_API_KEY`, model via `DEPLENS_AI_MODEL`), it can also ask for a summary: you see the exact text first, it contains no file paths or source code, and every claim either cites an evidence id (`D1`, `E2`) or is marked as a guess. In the UI the same flow is on the plan page under "What changes in …". `GITHUB_TOKEN` is optional and raises GitHub's rate limit ([ADR-0017](docs/adr/0017-explaining-changes.md)).

The UI binds to `127.0.0.1` only and is protected by a per-run token in the printed URL ([ADR-0014](docs/adr/0014-local-server-security-and-embedded-ui.md)).

Every command accepts `-json`. `drift`, `dupes`, `peers` and `undeclared` accept `-check`, which exits with status 1 when problems are found — handy in CI:

```yaml
- run: deplens drift -check && deplens peers -check && deplens undeclared -check
```

Example:

```text
$ deplens why react
react@19.1.0
direct dependents (7): @testing-library/react-hooks@8.0.1 [peer], next@15.3.0 [peer], ..., @fixture/web [prod], @fixture/ui [dev]

chains from workspaces:
@fixture/web → react@19.1.0 [prod]
@fixture/web → next@15.3.0 [prod] → react@19.1.0 [peer]
@fixture/web → @testing-library/react-hooks@8.0.1 [dev] → react@19.1.0 [peer]
```

## Documentation

- [Design](docs/design.md)
- [Architecture decisions (ADRs)](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
