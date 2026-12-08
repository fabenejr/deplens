import { useId, useState, type SubmitEvent } from 'react'
import { apiPost, asApiError, type ApiError } from '../api/client'
import type { PackageDetail, Plan, PlanRequest } from '../api/types'
import { useEcosystem } from '../ecosystem'
import { navigate } from '../route'
import { ErrorNote } from './Status'

/** Starts a plan and opens it. Resolving can take a while: the package manager runs in a temporary copy. */
export function usePlanStart() {
  const [pending, setPending] = useState<string | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const start = async (req: PlanRequest, label: string) => {
    setPending(label)
    setError(null)
    try {
      const plan = await apiPost<Plan>('plans', req)
      navigate({ view: 'plan', id: plan.id })
    } catch (e) {
      setError(asApiError(e))
      setPending(null)
    }
  }
  return { start, pending, error }
}

export function Resolving({ what }: { what: string }) {
  return (
    <p className="status resolving" role="status">
      Previewing {what}. The package manager is resolving it in a temporary copy, which can take a minute. Nothing in the repository changes.
    </p>
  )
}

type Mode = 'update' | 'replace' | 'remove'

const MODES: { mode: Mode; label: string }[] = [
  { mode: 'update', label: 'Update' },
  { mode: 'replace', label: 'Replace' },
  { mode: 'remove', label: 'Remove' },
]

/** Focus-mode panel to preview a change to a package that workspaces declare directly. */
export function ChangePanel({ detail }: { detail: PackageDetail }) {
  const [mode, setMode] = useState<Mode | null>(null)
  const [spec, setSpec] = useState('')
  const [withName, setWithName] = useState('')
  const [workspace, setWorkspace] = useState('')
  const { start, pending, error } = usePlanStart()
  const ids = useId()
  const { ecosystem, capabilities } = useEcosystem()
  const modes = MODES.filter((m) => capabilities.operations.includes(m.mode))

  // Workspaces that declare the package (any version), by path.
  const declaring = new Map<string, string>()
  for (const e of detail.dependents) {
    const n = detail.nodes[e.from]
    if (n?.kind === 'workspace' && n.path) declaring.set(n.path, n.label)
  }
  if (declaring.size === 0 || modes.length === 0) return null

  const submit = (ev: SubmitEvent<HTMLFormElement>) => {
    ev.preventDefault()
    if (!mode) return
    const req: PlanRequest = { kind: mode, package: detail.name, workspaces: workspace ? [workspace] : undefined }
    if (mode !== 'remove' && spec.trim()) req.spec = spec.trim()
    if (mode === 'replace') req.with = withName.trim()
    const what = mode === 'update' ? `the update of ${detail.name}` : mode === 'replace' ? `the replacement of ${detail.name}` : `the removal of ${detail.name}`
    void start(req, what)
  }

  return (
    <section className="change" aria-labelledby={`${ids}-title`}>
      <div className="change-bar">
        <h2 id={`${ids}-title`}>Change it</h2>
        <div className="segmented" role="group" aria-label="Kind of change">
          {modes.map((m) => (
            <button key={m.mode} type="button" aria-pressed={mode === m.mode} onClick={() => setMode(mode === m.mode ? null : m.mode)} disabled={pending !== null}>
              {m.label}
            </button>
          ))}
        </div>
      </div>
      {mode && (
        <form className="change-form" onSubmit={submit}>
          {mode === 'replace' && (
            <label>
              With package
              <input className="mono" required value={withName} onChange={(e) => setWithName(e.target.value)} placeholder="valibot" spellCheck={false} autoComplete="off" />
            </label>
          )}
          {mode !== 'remove' && (
            <label>
              Version range
              <input className="mono" value={spec} onChange={(e) => setSpec(e.target.value)} placeholder="latest" spellCheck={false} autoComplete="off" />
            </label>
          )}
          <label>
            In
            <select value={workspace} onChange={(e) => setWorkspace(e.target.value)}>
              <option value="">every workspace that declares it ({declaring.size})</option>
              {[...declaring].map(([path, label]) => (
                <option key={path} value={path}>
                  {label}
                </option>
              ))}
            </select>
          </label>
          <button type="submit" className="primary" disabled={pending !== null}>
            Preview change
          </button>
        </form>
      )}
      {mode === 'remove' && !pending && (
        <p className="muted hint">
          {ecosystem.id === 'node'
            ? 'Removes it from dependencies, devDependencies, optionalDependencies and peerDependencies.'
            : `Removes every declaration of it in ${ecosystem.manifest}.`}
        </p>
      )}
      {pending && <Resolving what={pending} />}
      {error && <ErrorNote error={error} />}
    </section>
  )
}
