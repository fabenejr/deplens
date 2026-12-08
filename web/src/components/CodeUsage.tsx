import { Fragment } from 'react'
import type { CodeRef, PackageDetail, Usage } from '../api/types'

// How an import is written, per ecosystem; the usual forms need no note.
const KIND_NOTE: Record<string, string | null> = {
  esm: null,
  reexport: 're-exported',
  cjs: 'require',
  dynamic: 'dynamic import',
}

/** A path that may break after each "/" but never inside a name. */
export function FilePath({ path }: { path: string }) {
  const parts = path.split('/')
  return parts.map((p, i) => (
    <Fragment key={i}>
      {p}
      {i < parts.length - 1 && (
        <>
          /<wbr />
        </>
      )}
    </Fragment>
  ))
}

function symbolLabel(s: string) {
  if (s === '*') return 'whole module'
  if (s === 'default') return 'default export'
  return s
}

/** Where the repository's own code imports the focused package (ADR-0005, layer 2). */
export function CodeUsage({ usage, detail }: { usage: Usage; detail: PackageDetail }) {
  const refs = usage.references
  const direct = detail.dependents.some((e) => detail.nodes[e.from]?.kind === 'workspace')
  const workspaces = new Set(refs.map((r) => r.workspace))
  const showVersion = !detail.version && detail.versions.length > 1

  // Group rows by workspace, keeping file order inside each.
  const groups = new Map<string, CodeRef[]>()
  for (const r of refs) groups.set(r.workspace, [...(groups.get(r.workspace) ?? []), r])

  return (
    <section className="usage" aria-labelledby="usage-title">
      <h2 id="usage-title">Where your code imports it</h2>
      {refs.length === 0 ? (
        <p className="intro">
          {direct
            ? 'No source file imports it. Tools, config files and package scripts can still use it.'
            : 'Your code does not import it: it comes in through other packages.'}
        </p>
      ) : (
        <>
          <p className="intro">
            {usage.files} {usage.files === 1 ? 'file' : 'files'} in {workspaces.size} {workspaces.size === 1 ? 'workspace' : 'workspaces'}
            {usage.symbols.length > 0 ? ' use:' : ', for side effects only.'}
          </p>
          {usage.symbols.length > 0 && (
            <ul className="symbols" aria-label="Imported symbols, by number of files">
              {usage.symbols.map((s) => (
                <li key={s.name} className={s.typeOnly ? 'type-only' : ''} title={s.typeOnly ? 'Only imported as a type' : undefined}>
                  <span className="mono">{symbolLabel(s.name)}</span>
                  <span className="muted"> {s.files}</span>
                </li>
              ))}
            </ul>
          )}
          <table className="refs">
            <thead>
              <tr>
                <th scope="col">Workspace</th>
                <th scope="col">File</th>
                <th scope="col">Imports</th>
              </tr>
            </thead>
            <tbody>
              {[...groups].map(([ws, rows]) =>
                rows.map((r, i) => {
                  const notes = [KIND_NOTE[r.kind], r.typeOnly ? 'type only' : null, r.viaRoot ? 'declared only at the root' : null, showVersion ? r.version : null].filter(Boolean)
                  return (
                    <tr key={`${r.file}:${r.line}:${r.specifier}`} className={i === 0 ? 'group-start' : ''}>
                      {i === 0 && (
                        <th scope="row" rowSpan={rows.length}>
                          {ws}
                        </th>
                      )}
                      <td className="mono file">
                        <FilePath path={r.file} />
                        <span className="muted">:{r.line}</span>
                      </td>
                      <td>
                        <span className="mono">{r.symbols.length ? r.symbols.map(symbolLabel).join(', ') : 'side effect'}</span>
                        {r.specifier !== detail.name && <span className="mono muted"> from {r.specifier}</span>}
                        {notes.length > 0 && <span className="muted"> ({notes.join(', ')})</span>}
                      </td>
                    </tr>
                  )
                }),
              )}
            </tbody>
          </table>
          {usage.truncated && <p className="muted">Showing the first {refs.length} imports.</p>}
        </>
      )}
    </section>
  )
}
