# 0021. AI settings in the web UI

- Status: Accepted
- Date: 2026-12-08
- Amends: [0014](0014-local-server-security-and-embedded-ui.md), [0018](0018-ai-providers-and-credentials.md), [0019](0019-mcp-server-and-chatgpt-sign-in.md)

## Context

The AI provider could be set up only with `deplens auth`, and `deplens ui` chose it once, when it started. Setting one up or switching meant going to a terminal and restarting. Doing it in the page means the local server now receives keys, writes the user's AI configuration and can send a key somewhere, which no endpoint did before.

## Decision

### One implementation

Saving, signing in, signing out and testing live in `internal/aiconfig`, used by both `deplens auth` and the server. The server keeps the selected provider in a value it replaces atomically, and serializes access to the configuration.

### Endpoints

`GET /api/ai` and `GET /api/ai/login` read. `save`, `use`, `test`, `logout`, `login` and `login/cancel` under `/api/ai/` are POSTs that need what the other write endpoints need: the session token, a same-origin `Origin` and a JSON body. Browser sign-in (OpenRouter and ChatGPT) runs in the server with the same one-time loopback callback as the CLI; the page gets the address of the sign-in page and polls for the result. One sign-in is waited for at a time.

### Keys

- **A key only goes in.** No response has a field for one. The page learns where a key is kept, or the name of the environment variable that holds it, never its value.
- Errors are cleared of the key before they are returned. The adapters now remove it from a provider's message before shortening that message, so a cut cannot leave part of it. Server URLs are not echoed in errors, and are shown without user, password or query.
- Values that cannot be a key are refused, as is a key repeated in the model or URL field.
- The rules of ADR-0018 hold: a saved key is used only with the URL it was saved for, plain http with a key is allowed only on loopback, and redirects are not followed. Saving with an empty key keeps the saved one only when the URL is unchanged; otherwise it is deleted.
- `test` takes only a provider name, so it cannot be used to send a saved key to a new address.
- Nothing is read from the analyzed repository.

### Precedence and consent

`-provider`, `-model` and the environment variables keep winning over what is saved; the page lists those in effect instead of silently ignoring a choice. Since the provider can now change while the page is open, the request for a summary names the provider and model the user was shown, and is refused if they are no longer the selected ones.

## Consequences

- A provider can be set up, tested and switched without a terminal or a restart.
- Whoever has the session token can now change where summaries go and spend the user's account with test requests. They could already request summaries; this is the same trust boundary as ADR-0014.
- An environment key such as `DEPLENS_AI_API_KEY` is sent to whatever server URL is selected, which can now be changed in the page as well as with `deplens auth`. The page says so next to the field.
- A key typed in the page exists in the browser's memory until it is saved, and travels over plain http on loopback.
