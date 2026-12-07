# deplens

**See, explain and safely change the dependencies of your Node.js monorepo.**

> ⚠️ Early stage — milestone **M0** (scanner spike) done, **M1** next. Nothing to install yet. See the [roadmap](docs/roadmap.md).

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
| M1 | pnpm lockfile + headless CLI (`why`, `drift`, `dupes`, `peers`) | planned |
| M2 | Web UI: dashboard + focus mode | planned |
| M3 | Code references in the graph + npm lockfile | planned |
| M4 | Planner: simulate, apply, align, catalogs | planned |
| M5 | AI impact reports (Gemini first, pluggable) | planned |

## Try the M0 scanner

Requires Go and a C compiler (see [CONTRIBUTING](CONTRIBUTING.md)).

```sh
go build -o bin/ ./cmd/deplens
./bin/deplens scan path/to/your/project          # packages, files and symbols used
./bin/deplens scan -json path/to/your/project    # per-file details
```

## Documentation

- [Design](docs/design.md)
- [Architecture decisions (ADRs)](docs/adr/README.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
