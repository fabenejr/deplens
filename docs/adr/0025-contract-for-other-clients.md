# 0025. A contract for other clients of the local server

- Status: Accepted
- Date: 2026-12-08
- Amends: [0014](0014-local-server-security-and-embedded-ui.md), [0016](0016-planning-and-applying-changes.md)

## Context

A VS Code extension, in its own repository, runs the deplens binary and talks to the local server. The Go packages are internal, so the HTTP API is all it can use. Until now that API only served the web UI built into the same binary: both changed together, the address was printed for people, and the graph was read once at startup and again after applying a plan. A separate client may meet a binary older or newer than itself, and an editor stays open while the user installs packages or switches branches.

## Decision

### Startup

`deplens ui -json` prints exactly one line on stdout once the server is listening:

```json
{"apiVersion":1,"version":"0.2.0","url":"http://127.0.0.1:50123","token":"<64 hex digits>"}
```

Every other message goes to stderr, without the token, so a client can log stderr as it is. The line is opt-in: printed by default, it would reach logs that only know how to hide `#token=`. Without `-json` the output is unchanged, `open:` line included. `-json` does not imply `-no-open`. A binary without the flag exits with status 2, which tells the client it is too old.

### API version

`APIVersion` is an integer in `internal/server/api.go`, separate from the release version. `GET /api/version` returns it with the release version; the endpoint needs the token like any other. A client refuses a number it does not know. The number grows when an endpoint or field is removed or renamed, or changes meaning or type. Additions keep it, so clients ignore fields they do not know. `/api/version` and its two fields stay in every API version.

The server keeps the security model of ADR-0014: loopback only, a random token per session, no CORS. A client that is not a browser sets `Origin` to the server's own origin on writes, as ADR-0016 requires; that check protects browsers, while the token is what authenticates.

### Reloading

Before answering an API request that carries the token, the server compares the size and modification time of the ecosystem's lockfiles with those it last read. If they differ it reads the lockfile again, resolves the already scanned imports against the new graph and swaps its state atomically. If the lockfile cannot be read (half written, merge conflict, removed), the last graph stays, `Overview.reloadError` says why, and the file is read again once it changes.

Checking on request needs no new dependency and no background goroutine, and costs one or two `stat` calls. File notifications were rejected: they differ per platform and the client must ask for the data anyway. A client that wants to know when to ask watches the lockfile itself.

### Types

Each release carries `web/src/api/types.ts` as `deplens_api_types.ts`, listed in `checksums.txt` and covered by the provenance attestation. It includes `APIVersion`.

## Consequences

- The HTTP API is now a public interface: breaking it needs a new `APIVersion` and a minor release before 1.0.
- Answers follow installs and branch switches without restarting deplens. The web UI shows the new data when the page is reloaded, and does not yet show `reloadError`.
- Only lockfiles are watched. Source files are scanned once at startup, so imports added or removed later need a restart, and so does an edit to a manifest that leaves the lockfile as it was.
- The first request after a change waits for the reload.
- A rewrite that keeps both size and modification time goes unnoticed.
