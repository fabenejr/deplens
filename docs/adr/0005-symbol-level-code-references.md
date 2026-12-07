# 0005. Symbol-level code references

- Status: Accepted
- Date: 2026-12-07

## Context

"Click a library and see all references" has three layers: (1) graph references (who depends on it), (2) code references (files that import it), and (3) non-import references (config strings, scripts, `@types/*`, dynamic imports). Impact analysis is only useful if it knows *which APIs* of a library the code uses.

## Decision

v1 implements layers 1 and 2. Layer 2 goes down to imported symbols (named, default, namespace, re-exports, type-only, CommonJS `require` with destructuring). Layer 3 is implemented as heuristics and labeled "probable" in the UI. The scanner only extracts imports/exports with a fast syntax parser; it does not type-check. It honors `tsconfig` `paths` and workspace package names so internal aliases are not confused with npm packages.

## Consequences

- Enables "you use `format` and `parseISO`; `format` changed in v4" style analysis.
- Namespace imports (`import * as _`) and dynamic access lose precision; those are reported as `*`.
- Larger v1 scope; mitigated by the M0 spike (ADR-0011).
