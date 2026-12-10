# 0026. Showing the UI inside the editor

- Status: Accepted
- Date: 2026-12-10
- Amends: [0014](0014-local-server-security-and-embedded-ui.md), [0025](0025-contract-for-other-clients.md)

## Context

The VS Code extension (ADR-0025) opened the dashboard in the system browser. Users want it in an editor tab next to their code, while keeping the browser as an option. VS Code shows such content in a webview, which can only show the local server's page inside a frame. ADR-0014 sends `frame-ancestors 'none'`, so the page cannot be framed at all; that header protects against clickjacking, where another site frames the UI and tricks the user into clicking Apply.

## Decision

`deplens ui -embed` sends `frame-ancestors vscode-webview: vscode-file:` instead of `'none'`. Those are the schemes of the documents of VS Code and of editors built on it; a web page cannot have them, so no site can frame the UI. Without the flag nothing changes. The flag is opt-in because only an editor that frames the UI needs it.

Inside a webview the frame cannot open windows. When the UI is framed, a link meant for a new tab is posted to the parent as `{type: "deplens.openExternal", url}`, with `http:` and `https:` URLs only; the editor opens it in the browser. The message never carries the token.

A binary without the flag exits with status 2 and `flag provided but not defined: -embed`, so a client can start it again without the flag and fall back to the browser.

## Consequences

The token, loopback and `Origin` checks of ADR-0014 and ADR-0016 are unchanged: requests from the frame come from the server's own origin. Any program running as the user that can load `vscode-webview:` documents could frame the UI, but such a program can already read the token from the process. The editor must still open http links itself, and a remote window must forward the port as before.
