# 0024. Reading Cargo projects

- Status: Accepted
- Date: 2026-12-08
- Amends: [0013](0013-package-instances-as-graph-nodes.md)

## Context

Rust is the second ecosystem behind the interface of [ADR-0022](0022-ecosystems.md). `Cargo.lock` records every resolved package and what each one depends on, but not which entries are the workspace, whether a dependency is a normal, build or dev one, what requirement was written, or under which name the code uses it. Those are in the manifests.

`cargo metadata` reports all of it. Using it would require a Rust toolchain on the machine, it can reach the network to fetch the registry index, and it makes Cargo read configuration from the repository, which can point it at other programs.

## Decision

deplens reads `Cargo.lock` (versions 1 to 4) and the `Cargo.toml` of each workspace member itself. It never runs Cargo or any code of the project or its dependencies, and needs no toolchain.

- **Members** are found as Cargo finds them: the root package, the `members` patterns of `[workspace]` and every path dependency inside the repository, minus `exclude`. Without `[workspace]`, the root package is the only one. Only files inside the repository are read, also through symbolic links, so a member outside it is shown as an ordinary package.
- **Direct dependencies** take their kind, requirement and rename (`package =`) from the member's manifest, including `workspace = true` inheritance and `[target.*]` tables. All targets and features count, as in the lockfile.
- **Edge kinds** are `prod`, `dev`, `optional` (a normal dependency a feature turns on) and a new `build`. A normal dependency covers the same one also listed as a dev or optional dependency.
- **Transitive dependencies** are all `prod`: the lockfile does not tell their build dependencies apart, and their renames and registry manifests are not read. Their dev-dependencies are never in it.
- **The same name and version from two sources** (a registry and git, for instance) is two instances of one package.
- **Requirements** follow Cargo, not npm: `1.2` means `^1.2`, commas combine comparators, and a pre-release matches only a requirement that names one.

Capabilities declared: build dependencies, nothing else. Peer dependencies and deprecations do not exist in a lockfile; code references, planning and explaining are later steps.

## Consequences

- `why`, `drift`, `dupes`, the web UI and the read-only MCP tools work on a machine without Rust.
- `why` can show links that `cargo tree` leaves out by default: those of other targets, of features that are off, and the few that a lockfile locks without any feature turning them on.
- Manifest rules that Cargo adds have to be followed here too. CI compares the fixtures with `cargo tree`.
- Yanked versions are not reported: only the registry knows them.
- A Cargo project without a committed `Cargo.lock` (some libraries) is not read.
