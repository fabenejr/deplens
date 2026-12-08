# 0023. Python: reading uv.lock

- Status: Accepted
- Date: 2026-12-08
- Amends: [0022](0022-ecosystems.md)

## Context

Python is the second ecosystem. Its support comes in three steps: reading the lockfile, then reading the code, then planning and explaining. The first has to be useful on its own and must not claim what the other two will bring.

`uv.lock` differs from the Node.js lockfiles in ways the graph did not cover. It is **universal**: one file resolves for every platform and Python version, so a package may appear at several versions that are never installed together. And it has **extras**: dependencies of a package that exist only for the dependents that ask for them.

## Decision

### What is read

`uv.lock` (lock format 1), and nothing else: no package is installed, built or run, and no `pyproject.toml` is needed. The ecosystem is `python`. `poetry.lock` is left for later.

Workspace members are the packages under `[manifest]`, or else the project at the root. A path dependency that is not a member is a package like any other. A workspace root that is not a project gets a workspace node for the dependency groups it declares. Dependency groups are `dev` edges and extras are `optional` edges.

### Versions and names

Versions and specifiers follow [PEP 440](https://peps.python.org/pep-0440/), written in `internal/pypi` instead of reusing semantic versioning, which orders and matches them differently. Pre-releases are not left out of a range, because the version asked about is already resolved. As elsewhere, a range that cannot be read counts as satisfied.

Package names are compared as PyPI does ([PEP 503](https://peps.python.org/pep-0503/)): `PyYAML` and `pyyaml` are one package. The graph carries the normalization, so `why`, the search and the package page accept either.

### Extras

An edge now records the extra it belongs to and the extras it asks for. A chain goes through a dependency of an extra only when the edge above it asks for that extra, so `why` gives the same chains as `uv tree`. The install map follows the same rule.

### Forked versions

All versions in the lockfile are in the graph, whatever their markers. `dupes` lists them and says what it means in a Python project. `drift` reports a package only when two workspaces resolve different sets of versions: a version forked by Python version inside one project is not drift.

Environment markers are not evaluated. The answer is about the lockfile, not about one machine.

### Capabilities

Python declares none of the optional capabilities yet: no peers, no deprecations (the lockfile does not record yanked or deprecated releases), no code references, no planning and no explaining. `deprecations` is a new capability, so the web UI does not say there are none when it cannot know.

## Consequences

- `internal/graph` and `internal/model` changed, against what ADR-0022 expected of a new ecosystem: extras and forks are properties of the graph that no Node.js lockfile has. For Node.js the new fields are empty and the behaviour is the same.
- A new dependency, `github.com/pelletier/go-toml/v2`, parses the lockfile. Editing `pyproject.toml` while keeping its comments, needed for planning, is a separate problem.
- One workspace may be shown with two versions of a package, each for some environment.
- Planning must make sure that resolving executes no third-party build code ([ADR-0016](0016-planning-and-applying-changes.md)), and explaining needs the changelog reader to order versions as PEP 440 does.
