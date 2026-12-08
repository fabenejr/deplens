import { useState } from 'react'
import { apiPost, asApiError, useApi, type ApiError } from '../api/client'
import type { ApplyResult, CodeImpact, DirectChange, Plan, PlanFile, PlanProblem } from '../api/types'
import { useEcosystem } from '../ecosystem'
import { FilePath } from './CodeUsage'
import { ExplainSection } from './Explain'
import { KindMark } from './kinds'
import { Link } from './Link'
import { ErrorNote, Loading } from './Status'

function plural(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`
}

const PROBLEM_NAMES: Record<PlanProblem['kind'], string> = {
  drift: 'drift',
  duplicate: 'installed twice',
  peer: 'peer',
  deprecated: 'deprecated',
  undeclared: 'undeclared import',
}

/** A simulated change: what it writes, what it changes, and the button that commits it. */
export function PlanView({ id }: { id: string }) {
  const res = useApi<Plan>(`plans/${encodeURIComponent(id)}`)
  const { capabilities } = useEcosystem()
  if (res.status === 'loading') return <Loading />
  if (res.status === 'error') {
    return (
      <>
        <ErrorNote error={res.error} />
        {res.error.status === 404 && <p>Previews are kept in memory: start the change again from the package page.</p>}
      </>
    )
  }
  const p = res.data
  const breaking = p.code.filter((c) => c.breaks)

  return (
    <article className="plan">
      <header className="plan-head">
        <p className="muted">Preview, resolved with {p.manager} in a temporary copy</p>
        <h1>{p.title}</h1>
        <p className="plan-verdict">
          <Verdict plan={p} breaking={breaking.length} />
        </p>
      </header>

      <ApplyPanel plan={p} />

      {(p.introduced.length > 0 || p.fixed.length > 0) && (
        <section className="plan-section" aria-labelledby="plan-problems">
          <h2 id="plan-problems">Health</h2>
          <div className="problem-delta">
            <ProblemList title="Introduces" problems={p.introduced} bad />
            <ProblemList title="Fixes" problems={p.fixed} />
          </div>
        </section>
      )}

      {p.codeScanned && (
        <section className="plan-section" aria-labelledby="plan-code">
          <h2 id="plan-code">Code that imports what changes</h2>
          {p.code.length === 0 ? (
            <p className="muted">No source file imports a package whose version changes.</p>
          ) : (
            p.code.map((c) => <Impact key={c.package + c.workspace} impact={c} />)
          )}
        </section>
      )}

      {capabilities.explain && p.explainable.length > 0 && <ExplainSection plan={p} />}

      <section className="plan-section" aria-labelledby="plan-versions">
        <h2 id="plan-versions">Installed versions</h2>
        {p.versions.length === 0 ? (
          <p className="muted">No installed version changes.</p>
        ) : (
          <table className="versions-table">
            <thead>
              <tr>
                <th scope="col">Package</th>
                <th scope="col">Now</th>
                <th scope="col">After</th>
              </tr>
            </thead>
            <tbody>
              {p.versions.map((v) => (
                <tr key={v.name}>
                  <th scope="row">
                    <Link to={{ view: 'package', name: v.name }} className="pkg">
                      {v.name}
                    </Link>
                  </th>
                  <td className="mono">{v.before.join(', ') || <span className="muted">not installed</span>}</td>
                  <td className="mono">{v.after.join(', ') || <span className="muted">removed</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {p.direct.length > 0 && <DirectTable rows={p.direct} />}
      </section>

      <section className="plan-section" aria-labelledby="plan-files">
        <h2 id="plan-files">Files it writes</h2>
        {p.files.map((f) => (
          <FileDiff key={f.path} file={f} manager={p.manager} />
        ))}
      </section>
    </article>
  )
}

function Verdict({ plan: p, breaking }: { plan: Plan; breaking: number }) {
  const parts: string[] = [plural(p.files.length, 'file changes', 'files change')]
  parts.push(p.versions.length === 0 ? 'no installed version moves' : `${plural(p.versions.length, 'package changes', 'packages change')} version`)
  if (p.fixed.length) parts.push(`${plural(p.fixed.length, 'problem', 'problems')} fixed`)
  return (
    <>
      {parts.join(', ')}
      {p.introduced.length > 0 && (
        <>
          {', '}
          <span className="bad">{plural(p.introduced.length, 'problem', 'problems')} introduced</span>
        </>
      )}
      {breaking > 0 && (
        <>
          {', '}
          <span className="bad">imports break in {plural(breaking, 'workspace', 'workspaces')}</span>
        </>
      )}
      .
    </>
  )
}

function ApplyPanel({ plan }: { plan: Plan }) {
  const { installed } = useEcosystem().ecosystem
  const [state, setState] = useState<{ status: 'idle' } | { status: 'applying' } | { status: 'error'; error: ApiError } | { status: 'done'; result: ApplyResult }>(
    plan.applied ? { status: 'done', result: plan.applied } : { status: 'idle' },
  )
  const apply = async () => {
    setState({ status: 'applying' })
    try {
      setState({ status: 'done', result: await apiPost<ApplyResult>(`plans/${encodeURIComponent(plan.id)}/apply`, {}) })
    } catch (e) {
      setState({ status: 'error', error: asApiError(e) })
    }
  }

  if (state.status === 'done') {
    const r = state.result
    return (
      <section className="apply done" aria-live="polite">
        <p>
          Committed <span className="mono">{r.commit}</span> on the new branch <span className="mono">{r.branch}</span>, from {r.base}.
        </p>
        <p>
          Run <code>{r.next}</code> to update {installed}, then run your tests. deplens does not install packages because installing runs their scripts.
        </p>
        <p>
          <a href="/">Back to the overview</a> <span className="muted">(reloads the graph of the new branch)</span>
        </p>
      </section>
    )
  }
  return (
    <section className="apply" aria-live="polite">
      <div>
        <p>Commit this on a new branch. Your current branch stays as it is, and the working tree must have no uncommitted changes.</p>
        <p className="muted">deplens writes the files below and the lockfile {plan.manager} produced, then runs git commit with your hooks.</p>
      </div>
      <button type="button" className="primary" onClick={() => void apply()} disabled={state.status === 'applying'}>
        {state.status === 'applying' ? 'Committing…' : 'Commit on a new branch'}
      </button>
      {state.status === 'error' && <ErrorNote error={state.error} />}
    </section>
  )
}

function ProblemList({ title, problems, bad }: { title: string; problems: PlanProblem[]; bad?: boolean }) {
  return (
    <div className={bad && problems.length > 0 ? 'delta delta-bad' : 'delta'}>
      <h3>
        {title} <span className="muted">{problems.length}</span>
      </h3>
      {problems.length === 0 ? (
        <p className="muted">Nothing.</p>
      ) : (
        <ul>
          {problems.map((pr) => (
            <li key={pr.kind + pr.subject + pr.detail}>
              <span className="pkg">{pr.subject}</span> <span className="tag">{PROBLEM_NAMES[pr.kind]}</span>
              <br />
              <span className="muted">{pr.detail}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Impact({ impact: c }: { impact: CodeImpact }) {
  return (
    <div className={c.breaks ? 'impact impact-breaks' : 'impact'}>
      <p>
        <span className="pkg">{c.package}</span> in <span className="workspace-name">{c.workspace}</span>, {plural(c.files, 'file', 'files')}
        {c.breaks && <strong className="bad"> will no longer resolve: the workspace stops declaring it</strong>}
      </p>
      {c.symbols.length > 0 && (
        <p className="muted">
          Uses{' '}
          {c.symbols.map((s, i) => (
            <span key={s.name}>
              {i > 0 && ', '}
              <span className="mono">{s.name}</span>
            </span>
          ))}
        </p>
      )}
      <ul className="impact-refs">
        {c.references.slice(0, 8).map((r) => (
          <li key={r.file + r.line}>
            <FilePath path={r.file} />
            <span className="muted">:{r.line}</span>
          </li>
        ))}
        {c.references.length > 8 && <li className="muted">and {c.references.length - 8} more</li>}
      </ul>
    </div>
  )
}

function DirectTable({ rows }: { rows: DirectChange[] }) {
  const show = (spec?: string, version?: string) => {
    if (!spec && !version) return <span className="muted">not declared</span>
    if (!spec || spec === version) return version
    return (
      <>
        {spec} <span className="muted">({version})</span>
      </>
    )
  }
  return (
    <table className="versions-table">
      <caption>Direct dependencies of each workspace</caption>
      <thead>
        <tr>
          <th scope="col">Workspace</th>
          <th scope="col">Package</th>
          <th scope="col">Now</th>
          <th scope="col">After</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((d) => (
          <tr key={d.workspace + d.package + d.kind}>
            <td>
              <KindMark kind={d.kind} /> {d.workspace}
            </td>
            <th scope="row" className="pkg">
              {d.package}
            </th>
            <td className="mono">{show(d.beforeSpec, d.beforeVersion)}</td>
            <td className="mono">{show(d.afterSpec, d.afterVersion)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function FileDiff({ file: f, manager }: { file: PlanFile; manager: string }) {
  return (
    <figure className="file">
      <figcaption>
        <FilePath path={f.path} />
        <span className="muted">
          {' '}
          +{f.added} −{f.removed}
          {f.lockfile && `, generated by ${manager}`}
        </span>
      </figcaption>
      {f.diff.length > 0 && (
        <pre className="diff">
          {f.diff.map((l, i) =>
            l.op === '~' ? (
              <span key={i} className="diff-skip">
                {l.text}
                {'\n'}
              </span>
            ) : (
              <span key={i} className={l.op === '+' ? 'diff-add' : l.op === '-' ? 'diff-del' : undefined}>
                <span className="diff-op" aria-hidden="true">
                  {l.op === '=' ? ' ' : l.op === '-' ? '−' : '+'}
                </span>
                <span className="visually-hidden">{l.op === '+' ? 'added: ' : l.op === '-' ? 'removed: ' : ''}</span>
                {l.text}
                {'\n'}
              </span>
            ),
          )}
        </pre>
      )}
    </figure>
  )
}
