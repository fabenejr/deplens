# web

React + Vite + TypeScript UI, embedded into the `deplens` binary with `go:embed` (build tag `embedui`, see [ADR-0014](../docs/adr/0014-local-server-security-and-embedded-ui.md)). `pnpm build` writes to `../internal/webui/dist`.

`src/api/types.ts` is generated from `internal/server/api.go` by `make types`; do not edit it by hand. See [CONTRIBUTING](../CONTRIBUTING.md#working-on-the-web-ui) for the dev loop.
