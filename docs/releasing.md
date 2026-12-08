# Releasing

A release starts with a tag `vX.Y.Z` on `main`. [`release.yml`](../.github/workflows/release.yml) builds the binaries and creates a **draft** release; nothing is public until a maintainer publishes it. `CHANGELOG.md` is written by hand.

## Version numbers

deplens follows [Semantic Versioning](https://semver.org/). The public interface is the command line (commands, flags, exit codes and `-json` output), the MCP tools, the names of the release files and the HTTP API that `ui -json` announces. The API has its own version number, which other clients check ([ADR-0025](adr/0025-contract-for-other-clients.md)).

| Change | Before 1.0 | From 1.0 |
|---|---|---|
| Breaks the public interface | minor: `0.2.0` → `0.3.0` | major |
| Adds something | minor | minor |
| Only fixes | patch: `0.2.0` → `0.2.1` | patch |

A suffix such as `v0.2.0-rc.1` marks a pre-release. It never becomes "latest".

## What a release contains

| File | Platform |
|---|---|
| `deplens_linux_amd64.tar.gz` | Linux x64 |
| `deplens_linux_arm64.tar.gz` | Linux arm64 |
| `deplens_darwin_arm64.tar.gz` | macOS, Apple silicon |
| `deplens_darwin_amd64.tar.gz` | macOS, Intel |
| `deplens_windows_amd64.zip` | Windows x64 |
| `deplens_api_types.ts` | TypeScript types and version of the HTTP API |
| `checksums.txt` | SHA-256 of the files above |

Each archive holds one folder with the binary, `LICENSE`, `README.md` and `CHANGELOG.md`. Every platform is built on its own runner because the scanner needs cgo ([ADR-0011](adr/0011-go-backend-typescript-ui.md)). The Linux and Windows binaries are statically linked. The binaries are not code-signed; their origin is proven by a build provenance attestation.

## Steps

1. **Prepare a pull request.**
   - In `CHANGELOG.md`, rename `## Unreleased` to `## X.Y.Z - YYYY-MM-DD` and add an empty `## Unreleased` above it. This section becomes the release notes.
   - Set the same version in `internal/cli/cli.go` (`Version`) and `web/package.json`, so source builds report it. Release builds take the version from the tag.
   - Update the version note at the top of `README.md`.
2. **Merge it**, with CI green.
3. **Tag the merged commit and push the tag.**

   ```sh
   git switch main
   git pull --ff-only
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. **Wait for the `release` workflow.** It refuses a tag that is not on `main` or has no changelog section, and runs a smoke test on every archived binary.
5. **Check the draft** on the [Releases](https://github.com/fabenejr/deplens/releases) page. Download the archive for your system, then verify it and try the UI:

   ```sh
   gh release download vX.Y.Z -R fabenejr/deplens -D release-check
   cd release-check
   sha256sum --check checksums.txt      # macOS: shasum -a 256 -c checksums.txt
   gh attestation verify deplens_linux_amd64.tar.gz -R fabenejr/deplens
   ```

6. **Publish** the draft.

## Trying the workflow

A pre-release tag such as `v0.2.0-rc.1` runs the whole pipeline. It takes its notes from `## 0.2.0-rc.1`, or else `## 0.2.0`, or else `## Unreleased`. Delete the draft and the tag afterwards.

A pull request that changes `release.yml` or `.github/scripts/` builds and smoke-tests every platform without releasing.

## When something goes wrong

**The workflow failed.** For a passing problem (a runner or the network), use "Re-run failed jobs". If a draft was already created, delete it first. If the code has to change, remove the tag, fix `main` and tag again:

```sh
git push --delete origin vX.Y.Z
git tag --delete vX.Y.Z
```

**The draft is wrong.** Nothing is public yet: delete the draft and the tag as above.

**A published release is broken.** Never move or reuse its tag: downloads, checksums and the Go module proxy may already hold it.

1. Take it out of "latest" and point "latest" back at the last good version:

   ```sh
   gh release edit vX.Y.Z --prerelease
   gh release edit vPREVIOUS --latest
   ```

2. Say what is wrong at the top of its notes.
3. Fix it on `main` and release the next patch version.
4. If the source itself must not be used, add `retract vX.Y.Z` to `go.mod` in that patch release.

Delete a published release's files only when keeping them is dangerous, for example when they contain a secret or a serious vulnerability.
