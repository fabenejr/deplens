import { useState } from 'react'
import { apiPost, asApiError, type ApiError } from '../api/client'
import type { AIItem, AIReport, APIChange, Excerpt, ExplainTarget, Explanation, Plan } from '../api/types'
import { useEcosystem } from '../ecosystem'
import { Link } from './Link'
import { ErrorNote } from './Status'

const SEVERITY: Record<AIItem['severity'], string> = {
  breaking: 'breaking',
  behavior: 'behavior change',
  deprecation: 'deprecation',
  info: 'note',
}

const SOURCE: Record<Excerpt['source'], string> = {
  package: 'changelog in the package',
  release: 'GitHub release',
  repository: 'changelog in the repository',
}

type Lookup =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'error'; error: ApiError }
  | { status: 'ready'; data: Explanation }

/**
 * What changes in a package whose installed version moves: the changelog and
 * the type declaration diff, then, on request, an AI summary that cites them.
 */
export function ExplainSection({ plan }: { plan: Plan }) {
  const targets = plan.explainable
  const [pkg, setPkg] = useState(targets[0]?.package ?? '')
  const [lookups, setLookups] = useState<Record<string, Lookup>>({})
  const target = targets.find((t) => t.package === pkg)
  if (!target) return null
  const lookup = lookups[pkg] ?? { status: 'idle' }

  const load = async () => {
    setLookups((l) => ({ ...l, [pkg]: { status: 'loading' } }))
    try {
      const data = await apiPost<Explanation>(`plans/${encodeURIComponent(plan.id)}/explain`, { package: pkg })
      setLookups((l) => ({ ...l, [pkg]: { status: 'ready', data } }))
    } catch (e) {
      setLookups((l) => ({ ...l, [pkg]: { status: 'error', error: asApiError(e) } }))
    }
  }

  return (
    <section className="plan-section explain" aria-labelledby="plan-explain">
      <h2 id="plan-explain">What changes in {target.package}</h2>
      <div className="explain-bar">
        {targets.length > 1 ? (
          <label>
            <span className="visually-hidden">Package</span>
            <select value={pkg} onChange={(e) => setPkg(e.target.value)}>
              {targets.map((t) => (
                <option key={t.package} value={t.package}>
                  {t.package} {t.from} → {t.to}
                </option>
              ))}
            </select>
          </label>
        ) : (
          <span className="mono">
            {target.from} → {target.to}
          </span>
        )}
      </div>

      {lookup.status === 'idle' && <Start target={target} onStart={() => void load()} />}
      {lookup.status === 'loading' && (
        <p className="status" role="status">
          Reading {target.package}@{target.from} and @{target.to}, and its release notes…
        </p>
      )}
      {lookup.status === 'error' && (
        <>
          <ErrorNote error={lookup.error} />
          <p>
            <button type="button" className="quiet" onClick={() => void load()}>
              Try again
            </button>
          </p>
        </>
      )}
      {lookup.status === 'ready' && <Evidence key={pkg} planID={plan.id} x={lookup.data} />}
    </section>
  )
}

function Start({ target, onStart }: { target: ExplainTarget; onStart: () => void }) {
  const { apiDiff } = useEcosystem().capabilities
  return (
    <div className="explain-start">
      <p>
        {apiDiff
          ? 'Compare the type declarations of both versions with what your code imports, and collect the changelog entries in between.'
          : 'Collect the changelog entries between both versions.'}
      </p>
      <p className="muted">
        deplens downloads both versions from the registry and reads release notes on GitHub. Nothing is sent to an AI
        model at this step.
      </p>
      <button type="button" className="primary" onClick={onStart}>
        Compare {target.from} and {target.to}
      </button>
    </div>
  )
}

function Evidence({ planID, x }: { planID: string; x: Explanation }) {
  const { apiDiff } = useEcosystem().capabilities
  const e = x.evidence
  return (
    <>
      <Summary planID={planID} x={x} />

      {e.advisories.length > 0 && (
        <div className="evidence">
          <h3>Security advisories of {e.from}</h3>
          <ul className="advisories">
            {e.advisories.map((a) => (
              <li key={a.ref} id={`ev-${a.ref}`} tabIndex={-1}>
                <span className="mono muted">[{a.ref}]</span> <span className={`severity severity-${a.severity}`}>{a.severity}</span> <span className="mono">{a.id}</span>
                {a.aliases.length > 0 && <span className="muted mono"> {a.aliases.join(', ')}</span>} {a.summary}{' '}
                <strong>
                  {!a.known
                    ? `(unknown whether ${e.to} fixes it)`
                    : a.fixedByUpgrade
                      ? `(fixed in ${e.to})`
                      : a.fixed
                        ? `(not fixed in ${e.to}: first fixed in ${a.fixed})`
                        : `(not fixed in ${e.to}: no fix known)`}
                </strong>
              </li>
            ))}
          </ul>
        </div>
      )}

      {apiDiff && (
        <div className="evidence">
          <h3>Type declarations</h3>
          <p className="muted">
            {!e.scanned
              ? 'The code was not scanned, so every change is listed.'
              : e.api.allSymbols
                ? 'Your code imports the whole module, so every change is listed.'
                : e.used.length === 0
                  ? 'Your code imports no named symbol from it.'
                  : `Filtered to what your code imports: ${e.used.join(', ')}, and the types they mention.`}
          </p>
          {e.api.unsupported ? (
            <p className="muted">Not compared: {e.api.unsupported}.</p>
          ) : e.api.changes.length === 0 ? (
            <p>
              Nothing you use changed.{' '}
              <span className="muted">
                Whole API: {e.api.removed} removed, {e.api.changed} changed, {e.api.added} added.
              </span>
            </p>
          ) : (
            <>
              <ul className="api-changes">
                {e.api.changes.map((c) => (
                  <ApiChangeRow key={c.id} c={c} />
                ))}
              </ul>
              <p className="muted">
                {e.api.omitted > 0 && `${e.api.omitted} more not shown. `}
                Whole API: {e.api.removed} removed, {e.api.changed} changed, {e.api.added} added.
              </p>
            </>
          )}
          {e.api.partial && <p className="muted">Some re-exports could not be followed, so this list may be incomplete.</p>}
        </div>
      )}

      <div className="evidence">
        <h3>Changelog</h3>
        {e.excerpts.length === 0 ? (
          <p className="muted">No entries found for these versions.</p>
        ) : (
          e.excerpts.map((ex) => <ExcerptBlock key={ex.id} ex={ex} />)
        )}
        {e.omittedVersions > 0 && <p className="muted">{e.omittedVersions} patch releases left out to keep this short.</p>}
        {e.notes.length > 0 && (
          <ul className="notes">
            {e.notes.map((n) => (
              <li key={n} className="muted">
                {n}
              </li>
            ))}
          </ul>
        )}
      </div>
    </>
  )
}

function ApiChangeRow({ c }: { c: APIChange }) {
  const details = c.before || c.after || c.removedMembers.length + c.addedMembers.length + c.changedMembers.length > 0
  return (
    <li id={`ev-${c.id}`} className={c.change === 'removed' ? 'api-change api-removed' : 'api-change'} tabIndex={-1}>
      <span className="ev-id">{c.id}</span>
      <div>
        <p>
          <span className="api-verb">{c.change}</span> {c.kind} <span className="mono">{c.symbol}</span>
          {c.via && <span className="muted"> used through {c.via}</span>}
        </p>
        {details && (
          <details>
            <summary>Declarations</summary>
            <pre className="api-detail">
              {c.change === 'removed' ? `was: ${c.before ?? ''}` : c.after ? `before: ${c.before ?? ''}\nafter:  ${c.after}` : c.before}
              {c.removedMembers.map((m) => `\n− ${m}`).join('')}
              {c.changedMembers.map((m) => `\n~ ${m}`).join('')}
              {c.addedMembers.map((m) => `\n+ ${m}`).join('')}
            </pre>
          </details>
        )}
      </div>
    </li>
  )
}

function ExcerptBlock({ ex }: { ex: Excerpt }) {
  const url = /^https:\/\//.test(ex.location) ? ex.location : undefined
  return (
    <article id={`ev-${ex.id}`} className="excerpt" tabIndex={-1}>
      <header>
        <span className="ev-id">{ex.id}</span> <strong>{ex.version}</strong>{' '}
        <span className="muted">
          {SOURCE[ex.source]},{' '}
          {url ? (
            <a href={url} target="_blank" rel="noreferrer noopener">
              {shortURL(url)}
            </a>
          ) : (
            <span className="mono">{ex.location}</span>
          )}
        </span>
      </header>
      <pre>{ex.text}</pre>
      {ex.truncated && <p className="muted">Shortened.</p>}
    </article>
  )
}

function shortURL(u: string) {
  return u.replace(/^https:\/\/(www\.)?/, '')
}

type Ask = { status: 'idle' } | { status: 'sending' } | { status: 'error'; error: ApiError } | { status: 'done'; report: AIReport }

function Summary({ planID, x }: { planID: string; x: Explanation }) {
  const { apiDiff } = useEcosystem().capabilities
  const [ask, setAsk] = useState<Ask>(x.report ? { status: 'done', report: x.report } : { status: 'idle' })
  if (!x.provider) {
    return (
      <p className="explain-ai muted">
        For a summary of this evidence by an AI model, <Link to={{ view: 'ai' }}>choose a provider in the AI settings</Link>, then
        compare again. Each claim will cite the entries below.
      </p>
    )
  }
  const provider = x.provider
  if (ask.status === 'done') return <Report report={ask.report} />

  const send = async () => {
    setAsk({ status: 'sending' })
    try {
      const report = await apiPost<AIReport>(`plans/${encodeURIComponent(planID)}/explain/ai`, {
        package: x.evidence.package,
        payloadHash: x.payload.hash,
        provider: provider.name,
        model: provider.model,
      })
      setAsk({ status: 'done', report })
    } catch (e) {
      setAsk({ status: 'error', error: asApiError(e) })
    }
  }
  const chars = x.payload.system.length + x.payload.prompt.length
  return (
    <div className="explain-ai">
      <p>
        Ask {provider.model} to summarize this evidence. deplens sends {chars.toLocaleString()} characters to {provider.name}
        : the package name, both versions, the symbols you import, {apiDiff && 'the declaration changes '}and the changelog entries below.
        No file paths or source code.
      </p>
      {provider.name === 'chatgpt' && (
        <p className="muted">
          Using ChatGPT plan.{' '}
          <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer">
            Manage usage
          </a>
        </p>
      )}
      <details>
        <summary>See exactly what is sent</summary>
        <pre className="payload">
          {x.payload.system}
          {'\n\n'}
          {x.payload.prompt}
        </pre>
      </details>
      <button type="button" className="primary" onClick={() => void send()} disabled={ask.status === 'sending'}>
        {ask.status === 'sending' ? `Waiting for ${provider.model}…` : `Send to ${provider.model}`}
      </button>
      {ask.status === 'error' && <ErrorNote error={ask.error} />}
      <p className="muted">
        <Link to={{ view: 'ai' }}>Change the provider or model</Link>
      </p>
    </div>
  )
}

function Report({ report: r }: { report: AIReport }) {
  return (
    <div className="report" aria-live="polite">
      <p className="report-source muted">
        Summary by {r.provider} {r.model}
        {r.cached && ', saved from an earlier request'}. Claims without a citation are the model's guesses.
      </p>
      <p className="report-summary">{r.summary}</p>
      {r.items.length > 0 && (
        <ul className="claims">
          {r.items.map((it, i) => (
            <li key={i} className={`claim claim-${it.severity}${it.guess ? ' claim-guess' : ''}`}>
              <span className="severity">{SEVERITY[it.severity]}</span>
              <span>
                {it.claim}{' '}
                {it.guess ? (
                  <span className="guess">guess, no evidence cited</span>
                ) : (
                  it.citations.map((c) => <Cite key={c} id={c} />)
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** A citation jumps to its evidence without touching the URL. */
function Cite({ id }: { id: string }) {
  return (
    <a
      className="cite"
      href={`#ev-${id}`}
      onClick={(e) => {
        e.preventDefault()
        const el = document.getElementById(`ev-${id}`)
        if (!el) return
        if (el instanceof HTMLDetailsElement) el.open = true
        el.querySelector('details')?.setAttribute('open', '')
        el.scrollIntoView({ block: 'center', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
        el.focus({ preventScroll: true })
      }}
    >
      {id}
    </a>
  )
}
