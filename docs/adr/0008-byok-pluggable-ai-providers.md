# 0008. BYOK, pluggable AI providers (Gemini default)

- Status: Accepted
- Date: 2026-12-07

## Context

As an open-source project, deplens cannot pay for users' LLM usage. Teams have different provider preferences and some require local models.

## Decision

- An `ai.Provider` interface abstracts the model. Users bring their own key via environment/config.
- Gemini is the default provider for now. Other providers (Anthropic, OpenAI, any OpenAI-compatible endpoint such as Ollama/LM Studio) are additional adapters.
- Changelog sources, in order: the package tarball from the npm registry (`CHANGELOG.md`), GitHub Releases (optional `GITHUB_TOKEN`), the repository `CHANGELOG.md`. External migration guides are out of scope for v1. Every excerpt keeps its source URL/path.
- Results and fetched texts are cached locally by `(package, from, to, provider, model)`.
- Before the first call, the UI shows exactly what will be sent.

## Consequences

- No AI key → deplens works without the AI layer.
- No hosted backend, no recurring cost.
