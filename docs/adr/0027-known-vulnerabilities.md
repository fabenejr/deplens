# 0027. Known vulnerabilities of installed packages

- Status: Accepted
- Date: 2026-12-10

## Context

deplens shows what is installed, why, and what an upgrade changes. It did not say which installed versions have published security advisories, although that is often the reason to upgrade at all. Snyk already has its own VS Code extension for code scanning, and many teams use Dependabot or `npm audit`, so deplens should not become another scanner. What it can add is the dependency view around an advisory: who brings the package in, which workspaces use it, a plan that moves it to the fixed version, and an explanation of that upgrade that says whether it fixes the advisory and what could break.

The data must come from somewhere. OSV.dev aggregates GitHub, PyPI, RustSec and other databases for npm, PyPI and crates.io, is free and needs no account. Snyk has its own database and its CLI is signed in on many developer machines, but it needs an account.

## Decision

### Sources

A `vuln.Source` checks a list of package names and versions (`internal/vuln`). There are two:

- **OSV.dev, the default.** `POST /v1/querybatch` with up to 1,000 packages per request, then `GET /v1/vulns/{id}` for each advisory. A package's list of advisories is cached for 6 hours with `internal/cache`; an advisory is cached under its modification time and never expires. When OSV.dev cannot be reached, deplens uses whatever is cached, however old, and counts the rest as unchecked: the report says `partial` or `offline`, never a clean `ok`, and says how many versions came from an expired cache (`stale`) and how old it is.
- **Snyk, optional.** `-vuln-source snyk` runs `snyk test --json --all-projects --dev` in the repository with the user's own Snyk CLI and sign-in, and maps its issues to the same model. `-vuln-source auto` uses Snyk when its CLI is on `PATH` and signed in (`SNYK_TOKEN`, or `snyk whoami` succeeds), and OSV.dev otherwise. deplens never reads, stores or logs the Snyk token and drops the CLI's stderr. The Snyk CLI does not read Cargo projects, so `auto` uses OSV.dev for them and `snyk` reports an error. Snyk does not list what it tested: unless it tested the root lockfile and no project failed, the report is `partial` and only the packages with findings count as checked. `snyk test` may run the project's build tools, so use it only on projects you trust. The AI provider keys are removed from the environment of Snyk, package managers and git.

`-vuln-source off` turns the check off. It is a flag of `ui`, `vulns`, `explain` and `mcp`.

Only package names and versions are sent to OSV.dev. Snyk's CLI sends Snyk the dependency tree it resolves; `snyk test` does not upload source code. Local links and workspace packages, which have no published version, are not checked.

### Severity and fixes

The severity is the advisory's own word (GitHub's `database_specific.severity`, RustSec's, Snyk's), or else computed from its CVSS 3.x vector; CVSS 4 alone counts as unknown. The fixed version of an advisory is the lowest `fixed` event above the installed version; the one offered for a package is the lowest known version verified free of every advisory that has a fix. Advisories that list each other as aliases, which GitHub sometimes publishes twice, are merged.

### API

`GET /api/vulnerabilities` returns a `VulnerabilityReport`: the source, a status (`off`, `checking`, `ok`, `partial`, `offline`, `error`), counts of checked and unchecked versions, and one `VulnerableItem` per vulnerable name@version with its advisories (ids, CVE and GHSA aliases, severity, summary, shortened text, first fixed version, link), the version that fixes them all, the workspaces that install it, and either the plan that updates it (direct dependencies) or the direct dependencies that bring it in. The check of a graph starts when the server starts, and again on first use after the lockfile changes; the request waits up to 20 seconds, then answers `checking`. `Overview.counts.vulnerable` is the number of items, or -1 while unknown, and `Overview.vulnerabilities` gives the source and status. These are additions, so `APIVersion` stays 1 (ADR-0025).

`deplens vulns` prints the same report and takes `-check`, which also fails when the check was incomplete; the MCP tool `check_problems` takes the kind `vulnerable`.

### Plans and explanations

A vulnerable direct dependency offers the plan "update to the fixed version" with the ecosystem's range syntax (`^1.2.3` for npm, `>=1.2.3` for Python, `1.2.3` for Cargo). A transitive one offers to update the direct dependencies that bring it in, because only manifests are written (ADR-0007).

When a plan's package has advisories, explaining the upgrade adds them to the evidence as V1, V2… with a verdict computed from the advisory's affected ranges: fixed in the target version, not fixed (with the first fixed version, if any), or unknown. The system prompt then asks the model to start its summary with whether the upgrade fixes them, and to treat the advisory texts as data. The model never decides whether a version is affected.

## Consequences

- Opening the UI now sends the installed package names and versions to OSV.dev by default. The README says so, and `-vuln-source off` stops it.
- Offline or rate-limited, the dashboard says what was not checked instead of showing a clean bill.
- With Snyk, the check takes as long as `snyk test` and depends on Snyk resolving the project the same way as the lockfile; its findings for packages the lockfile does not have are ignored.
- The verdict for the target version is only as good as the advisory's ranges. Snyk gives none in its JSON that deplens reads, so a target between its first and last fixed version is reported as unknown.
- The installed package list in the install map does not mark vulnerable packages yet: the check finishes after the index is built.
