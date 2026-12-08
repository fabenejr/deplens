# Security policy

## Reporting a vulnerability

Please do not open a public issue, pull request or discussion about a security problem.

Report it privately with [Report a vulnerability](https://github.com/fabenejr/deplens/security/advisories/new) in the Security tab of this repository. If that form is not available to you, contact the maintainer, [@fabenejr](https://github.com/fabenejr), privately through the contact links on that GitHub profile and ask for a private channel before sending details.

Include what you can:

- the version (`deplens version`) or commit, and your operating system
- the steps or a small project that reproduces the problem
- what an attacker gains

You can expect an answer within a week. This is a project maintained in spare time, so a fix may take longer. Please give it a reasonable chance to be released before you publish details. You will be credited in the advisory unless you prefer not to be.

## Supported versions

deplens is at an early stage. Fixes go to the latest version and to the `main` branch.

## What is in scope

deplens reads projects you may not trust, runs a local web server and can store AI provider keys, so these matter in particular:

- code execution or file writes caused by analyzing a project ([ADR-0016](docs/adr/0016-planning-and-applying-changes.md))
- access to the local server without its token, or from another origin ([ADR-0014](docs/adr/0014-local-server-security-and-embedded-ui.md))
- leaked API keys, or data sent to a provider beyond what you were shown ([ADR-0018](docs/adr/0018-ai-providers-and-credentials.md), [ADR-0021](docs/adr/0021-ai-settings-in-the-web-ui.md))
