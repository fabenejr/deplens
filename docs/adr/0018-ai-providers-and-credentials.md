# 0018. AI providers and credentials

- Status: Accepted
- Date: 2026-12-07
- Amends: [0008](0008-byok-pluggable-ai-providers.md), [0017](0017-explaining-changes.md)

## Context

M5 shipped one adapter (Gemini) configured only through environment variables. Users want the model they already pay for, or a local one, and a way to set it up that does not depend on each shell's syntax for environment variables.

## Decision

### Adapters

`ai.New(Settings)` returns an `ai.Provider` for one of these:

| id | API | Default model |
|---|---|---|
| `gemini` | Gemini REST | `gemini-3.6-flash` |
| `anthropic` | Official Go SDK, Messages API | `claude-opus-5-5` |
| `openai` | Chat Completions | `gpt-6.2-astra` |
| `openrouter` | Chat Completions | `google/gemini-3.6-flash` |
| `ollama` | Chat Completions on this machine | none |
| `compatible` | Chat Completions on a server you name | none |

`Request.Schema` is standard JSON Schema; each adapter translates it. A server that rejects structured output (400 or 422) is asked once more with the schema written into the instructions. Answers are validated as in ADR-0017 either way.

For the newest Claude models the request sets medium effort and Anthropic's server-side `fallbacks: "default"`, so a request refused by the chosen model may be answered by another Claude model.

### Setup and storage

`deplens auth` (`login`, `status`, `use`, `logout`, `test`) replaces hand-written environment files:

- **OpenRouter** signs in through the browser (OAuth PKCE, S256). The callback is a one-time path on a random `127.0.0.1` port, with a five-minute deadline.
- **Anthropic** takes a key, or none: the SDK then uses the browser sign-in of Anthropic's `ant` CLI.
- **Gemini and OpenAI** offer no browser sign-in that deplens can use, so it opens the key page and reads the key without echoing it.

Settings are in `<user config dir>/deplens/config.json` (`DEPLENS_CONFIG_DIR` overrides it). Keys are in the operating system's keychain; where there is none they go to `credentials.json`, readable only by the user, and deplens says so.

### Resolution

- Provider: `-provider`, `DEPLENS_AI_PROVIDER`, the saved default, then the first of Gemini, Anthropic, OpenAI and OpenRouter with a key in the environment.
- Model: `-model`, `DEPLENS_AI_MODEL`, saved, default.
- Key: the provider's environment variable, then the saved key.

### Where keys may go

- **Nothing is read from the analyzed repository** (no `.env`, no project configuration): a repository must not be able to redirect a key or the data.
- Only `ollama` and `compatible` accept another URL (`-base-url`, `DEPLENS_AI_BASE_URL`). A saved key is used only with the URL it was saved for, plain http with a key is allowed only on loopback, and redirects are not followed.
- The `anthropic` adapter uses the official SDK, which also honors Anthropic's own environment variables, including `ANTHROPIC_BASE_URL`.

## Consequences

- Any of the providers can be tried without touching shell profiles.
- Report quality varies by model; local models may ignore the format, and then the summary fails with an explanation while the evidence stays.
- Ollama's default context window (4096 tokens) is smaller than a typical request; users must raise it (`OLLAMA_CONTEXT_LENGTH`).
- New dependencies: `anthropic-sdk-go`, `zalando/go-keyring`, `golang.org/x/term`.
