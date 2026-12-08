import type { EdgeRef } from '../api/types'
import { useEcosystem } from '../ecosystem'

export type Kind = EdgeRef['kind']

export const KINDS: { kind: Kind; label: string; hint: string }[] = [
  { kind: 'prod', label: 'dependency', hint: 'Installed and needed at runtime' },
  { kind: 'dev', label: 'dev dependency', hint: 'Only for building and testing the workspace' },
  { kind: 'peer', label: 'peer', hint: 'Provided by whoever installs the package' },
  { kind: 'optional', label: 'optional', hint: 'Installed when possible; failures are ignored' },
  { kind: 'build', label: 'build', hint: 'Needed to build, not at runtime' },
]

/** The kinds this ecosystem has. Cargo's optional dependencies are turned on by features. */
function useKinds() {
  const { ecosystem, capabilities } = useEcosystem()
  return KINDS.filter((k) => (k.kind !== 'peer' || capabilities.peers) && (k.kind !== 'build' || capabilities.buildDeps)).map((k) =>
    k.kind === 'optional' && ecosystem.id === 'rust' ? { ...k, hint: 'Compiled only when a feature turns it on' } : k,
  )
}

export function KindMark({ kind }: { kind: Kind }) {
  return <span className={`kind kind-${kind}`} title={useKinds().find((k) => k.kind === kind)?.hint} aria-label={kind} />
}

/** The legend doubles as the edge filter. */
export function KindFilter({ enabled, onToggle }: { enabled: Set<Kind>; onToggle: (k: Kind) => void }) {
  return (
    <fieldset className="kind-filter">
      <legend className="visually-hidden">Show dependency types</legend>
      {useKinds().map(({ kind, label, hint }) => (
        <label key={kind} className={enabled.has(kind) ? 'on' : 'off'} title={hint}>
          <input type="checkbox" checked={enabled.has(kind)} onChange={() => onToggle(kind)} />
          <svg width="28" height="8" aria-hidden="true">
            <line x1="1" y1="4" x2="27" y2="4" className={`stroke-${kind}`} />
          </svg>
          {label}
        </label>
      ))}
    </fieldset>
  )
}
