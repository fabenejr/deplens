# 0017. Explaining changes: evidence, API diff and cited AI reports

- Status: Accepted
- Date: 2026-12-07
- Amends: [0006](0006-deterministic-impact-set-optional-ai.md), [0008](0008-byok-pluggable-ai-providers.md)

## Context

M4 tells the user which files and symbols of their code touch a package whose version changes. It does not say what changed in the package. ADR-0006 settled that this is the one place where an AI model helps, as an interpreter of evidence that must cite it, and ADR-0008 settled that the user brings their own key. Still open: where the evidence comes from and how it is bounded, how two versions' APIs are compared, what exactly is sent to a provider and when, and how an answer is checked.

## Decision

### Evidence first, AI second

`deplens explain <pkg> [from] <to>` and the "What changes in …" section of a plan always start with evidence gathered without AI (`internal/explain.Gather`):

1. the target version's manifest and tarball, and the installed version's;
2. the API diff of their TypeScript declarations, filtered to what the repository imports;
3. changelog excerpts for the versions in between.

Each piece of evidence gets an id: `D1, D2, …` for declaration changes and `E1, E2, …` for changelog excerpts. An AI summary is a separate, explicit second step.

### Registry and tarballs (`internal/registry`)

- The registry is `https://registry.npmjs.org` or the `registry=` / `@scope:registry=` entries of the repository's `.npmrc`. Values with `${…}`, userinfo or a scheme other than http(s) are ignored. **No credentials are ever sent**, so private registries that need auth are not supported yet.
- Package names are validated; manifests are fetched per version (`GET <registry>/<name>/<version>`), and the returned name must match.
- Tarballs must be https (http only from an http registry) and are verified against `dist.integrity` (sha512), falling back to the legacy `dist.shasum` (sha1) only for old packages that publish nothing else. A package with neither is refused.
- Extraction is in memory with caps: 64 MB compressed, 256 MB uncompressed, 4000 entries, 4 MB per kept file, 48 MB kept. Only `package.json`, top-level changelogs and `.d.ts`/`.d.mts`/`.d.cts` files outside `node_modules` are kept. Paths must be clean and relative; nothing is written to disk.

### Changelogs (`internal/changelog`)

Sources, in order, until one has entries for the range:

1. a top-level `CHANGELOG`, `CHANGES`, `HISTORY`, `RELEASES` or `RELEASE-NOTES` file in the tarball;
2. GitHub Releases of the package's `repository` (up to 5 pages of 100, stopping once a page reaches the installed version; monorepo tags such as `pkg@1.2.3` are matched by package);
3. `CHANGELOG.md` in the repository's default branch (respecting `repository.directory`).

GitHub is called anonymously, or with `GITHUB_TOKEN` when it is set. Markdown is split into sections by headings that contain a version (ATX or setext, code fences skipped). Versions in `(from, to]` are kept; pre-releases only when `to` is one. Excerpts are capped at 4,000 characters each and 24,000 in total; when the budget runs out, majors are kept first, then minors, then the newest patches, and the number left out is reported.

### API diff (`internal/apidiff`)

The declaration entry point is found from `types`, `typings`, the types conditions of `exports["."]`, `main` with a declaration extension, then `index.d.ts`. The tree-sitter TypeScript grammar extracts exported symbols, following `export … from`, `export *`, `export * as`, imported bindings and `declare module "<pkg>"`, with cycle detection and limits (400 files, depth 12). Signatures are normalized (comments, whitespace, `export`/`declare`/`default` removed) and compared; classes, interfaces, enums and namespaces also report removed, added and changed members.

When the repository's code was scanned, changes are filtered to the symbols it imports, plus the exported types their declarations mention, transitively (reported as "used through"). A namespace import keeps everything. At most 60 changes are listed.

Limits, reported to the user rather than guessed around: `export =` modules, packages without declarations (their `@types/…` package is not consulted yet), and subpath exports (`pkg/sub`) are not compared.

### Provider (`internal/ai`)

`ai.Provider` is `Name`, `Model` and `Generate(ctx, Request{System, Prompt, Schema})`. The first adapter is Gemini over REST (`models/<model>:generateContent`, key in the `x-goog-api-key` header, JSON output with a response schema; no sampling parameters). The key comes from `GEMINI_API_KEY` or `GOOGLE_API_KEY`, the model from `DEPLENS_AI_MODEL` (default `gemini-3.6-flash`). Keys are scrubbed from error messages and never logged, cached or sent to the UI.

### What is sent, and consent

`BuildPayload` renders the evidence as text: package name, both versions, the names of the imported symbols, the declaration changes and the changelog excerpts. **It contains no file paths and no source code from the repository.** The exact system prompt and prompt are shown to the user, with their size, before anything is sent: `-dry-run` prints them in the CLI and the UI has "See exactly what is sent". With `-no-code` the code is not scanned, so no symbol names are sent and every API change is listed.

The payload is identified by the SHA-256 of its text. The server keeps the payload it showed for each plan and package, and `POST /api/plans/{id}/explain/ai` requires the same `payloadHash`; a different or missing hash is refused (409). So the UI can only send what the user was shown.

### Checking the answer

The model must answer with `summary` and up to 12 `items` (`claim`, `severity` in `breaking`/`behavior`/`deprecation`/`info`, `symbols`, `citations`). deplens then:

- drops citations that are not ids of the evidence;
- marks a claim left without citations as a **guess**, shown as such;
- normalizes unknown severities to `info` and caps lengths and counts.

Reports are cached by provider, model and payload hash, so asking again is free and shows "saved from an earlier request".

### Cache (`internal/cache`)

Exact-version manifests, tarball extracts, GitHub releases (12 hours) and reports live in `<user cache dir>/deplens` as JSON files named by SHA-256, written atomically and capped at 64 MB each.

### Server

`POST /api/plans/{id}/explain` gathers the evidence for one of the plan's packages whose installed version changes (`Plan.explainable`); `POST /api/plans/{id}/explain/ai` asks the provider. Both are writes under ADR-0016's rules (token, same origin, JSON), run one at a time (409 otherwise) with a 4-minute deadline. Without a key the AI route answers 503 and the UI explains how to set one.

### Static analysis

Snyk Code reports, all low severity:

- **SHA-1** in tarball verification: it checks the integrity the registry published for old packages, where it is the only hash available; it is not used for passwords or new data.
- **Path traversal** from the `-dir` flag, as in ADR-0015 and ADR-0016: the user names their own repository.
- **XSS** in test HTTP servers (`httptest`) that echo request paths: test-only code.

These findings are accepted.

## Consequences

- Most of the value (what changed in the API you use, and the release notes) is available with no AI and no key.
- An AI summary is never sent implicitly, and the user can read every byte of it beforehand.
- Claims are traceable to evidence; an uncited claim is visibly a guess.
- Explaining needs network access to the registry and GitHub; anonymous GitHub calls are rate-limited (`GITHUB_TOKEN` raises the limit).
- Not covered yet: authenticated registries, `@types/*` packages, subpath exports, providers other than Gemini, and explanations in focus mode outside a plan.
