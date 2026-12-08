# 0019. MCP server and Sign in with ChatGPT

- Status: Accepted
- Date: 2026-12-07
- Amends: [0008](0008-byok-pluggable-ai-providers.md), [0018](0018-ai-providers-and-credentials.md)

## Context

Users want to use the AI subscription they already pay for, signing in once, instead of creating API keys. Providers differ on whether a third-party tool may do that. OpenAI offers "Sign in with ChatGPT" to open-source, locally run apps. Anthropic does not let other apps offer the claude.ai login, and Google does not let them reuse the Gemini CLI login. All of their assistants, however, can call local tools through the Model Context Protocol (MCP).

## Decision

### `deplens mcp`: the assistant calls deplens

An MCP server on standard input/output, built with the official Go SDK, with four read-only tools: `why`, `find_references`, `check_problems` and `explain_upgrade`. The user's assistant runs the model with its own sign-in; deplens needs no key.

- The repository is fixed when the server starts (`-dir`); a tool call cannot point it elsewhere, and arguments that look like flags are rejected.
- Nothing is changed: planning and applying stay in the CLI and UI.
- `explain_upgrade` returns the same evidence as ADR-0017 with instructions to cite it. deplens cannot check the citations of an answer it does not see.
- Tool results, including file paths where a package is imported, go to the assistant's provider. This is wider than the payload of ADR-0017, which has no paths.
- MCP sampling (the server asking the client's model) is not used: it was deprecated in the 2026-07-28 revision of the specification.

### `chatgpt` provider: Sign in with ChatGPT

Following OpenAI's [documentation for open-source apps](https://developers.openai.com/siwc/token-sharing-open-source):

- OAuth with PKCE, `state` and `nonce`, a callback on a random `127.0.0.1` port, and a client registered on the first sign-in. There is no client secret.
- Inference is `POST /v1/responses` with `store: false` and `stream: true`; only `response.completed` counts as success. The structured-output field is not documented for this route, so a 400 is retried once with the schema in the instructions.
- The refresh token, which OpenAI replaces on every use, is kept in the keychain (or the private file of ADR-0018); access tokens stay in memory. A lock file keeps two processes from using the same refresh token.
- `deplens auth logout chatgpt` revokes the session at OpenAI and says so when that is not confirmed.
- The ID token's issuer, audience, nonce and expiry are checked, **not its signature**: it comes straight from the token endpoint over TLS, which OpenID Connect Core 3.1.3.7 accepts, and deplens grants nothing based on it. OpenAI's guide asks for signature validation; add it before deplens relies on the identity.

`openai` stays a separate provider that uses an API key.

## Consequences

- Claude, Gemini and ChatGPT subscribers can use deplens with no key, through their assistant.
- ChatGPT subscribers also get the summary inside the CLI and UI. The feature is in preview at OpenAI and may change; its tests run against a fake server.
- New dependency: `modelcontextprotocol/go-sdk`.
