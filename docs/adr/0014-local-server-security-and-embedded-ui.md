# 0014. Local server security and embedded UI

- Status: Accepted
- Date: 2026-12-07

## Context

`deplens ui` serves the dependency graph of a private repository over HTTP so a browser can render it ([ADR-0003](0003-local-cli-with-embedded-web-ui.md)). A local HTTP server is reachable by anything else running on the machine and, through the browser, by any web page the user has open: a malicious page can send requests to `127.0.0.1`, and DNS rebinding can make a hostile domain resolve to it. Later milestones add endpoints that write manifests and call AI providers with the user's key, so the protection has to be right from the first endpoint.

The UI is a separate TypeScript build ([ADR-0011](0011-go-backend-typescript-ui.md)), but contributors working only on Go must not need Node to build or test.

## Decision

The server listens on `127.0.0.1` only, on a random port unless `-port` is given. Each run creates a 32-byte random session token. The printed URL carries it in the fragment (`#token=…`), which browsers never send to servers or in `Referer`. The UI moves it into `sessionStorage`, removes it from the address bar and sends it as `Authorization: Bearer` on every API call; the server compares it in constant time. Cookies are not used, so cross-site requests cannot carry the credential.

Every request must have a loopback `Host` header (`127.0.0.1`, `localhost` or `[::1]`), which defeats DNS rebinding. The server sends no CORS headers. Responses carry a strict Content-Security-Policy (`default-src 'self'`, no inline or remote script, `frame-ancestors 'none'`; inline styles are allowed because the graph library positions nodes with them), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. The API is read-only in M2 and accepts only `GET`.

The UI bundle is embedded with `go:embed` behind the `embedui` build tag. Without the tag the binary serves a short page explaining how to build the UI, so `go build` and `go test` need no Node toolchain. Releases and the CI `web` job build with the tag. TypeScript API types are generated from `internal/server/api.go` with tygo, and CI fails if they are stale.

## Consequences

- Another local user or process that can read the terminal output or the browser's session storage can use the API; that is the same trust boundary as reading the repository itself.
- Opening the UI in a new tab or after a restart needs the printed URL again. That is deliberate: the token lives only as long as the process.
- Two builds exist (with and without the UI); the placeholder page makes the difference visible instead of failing.
- Write endpoints in M4 will additionally require a same-origin `Origin` header and a non-simple content type.
