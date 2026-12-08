import { useState } from 'react'
import { useApi } from '../api/client'
import type { EdgeRef, NodeRef, PackageDetail } from '../api/types'
import { ChainGraph } from './ChainGraph'
import { ChangePanel } from './Change'
import { CodeUsage } from './CodeUsage'
import { KINDS, KindFilter, KindMark, type Kind } from './kinds'
import { Link } from './Link'
import { ErrorNote, Loading } from './Status'

const ALL_KINDS = new Set<Kind>(KINDS.map((k) => k.kind))

/** Focus mode: why a package is here, what it pulls in, and what it expects. */
export function Focus({ name, version }: { name: string; version?: string }) {
  const res = useApi<PackageDetail>('package', { name, version })
  const [enabled, setEnabled] = useState<Set<Kind>>(ALL_KINDS)
  const toggle = (k: Kind) =>
    setEnabled((prev) => {
      const next = new Set(prev)
      if (next.has(k)) next.delete(k)
      else next.add(k)
      return next
    })

  if (res.status === 'loading') return <Loading />
  if (res.status === 'error') return <ErrorNote error={res.error} />
  const d = res.data

  return (
    <article className="focus">
      <header className="focus-head">
        <h1 className="pkg-title">{d.name}</h1>
        <p className="origin">
          <Origin detail={d} />
        </p>
        <nav className="versions" aria-label="Installed versions">
          {d.versions.length > 1 && (
            <Link to={{ view: 'package', name: d.name }} className={version ? '' : 'current'}>
              all versions
            </Link>
          )}
          {d.versions.map((v) => (
            <Link key={v} to={{ view: 'package', name: d.name, version: v }} className={v === version || d.versions.length === 1 ? 'current' : ''}>
              {v}
            </Link>
          ))}
          {d.instances.length > d.versions.length && !version && <span className="muted">{d.instances.length} copies, resolved with different peers</span>}
        </nav>
        {d.deprecated && (
          <p className="deprecation" role="note">
            Deprecated: {d.deprecated}
          </p>
        )}
      </header>

      <ChangePanel detail={d} />

      <section className="chains" aria-labelledby="chains-title">
        <div className="chains-bar">
          <h2 id="chains-title">Why it is installed</h2>
          <KindFilter enabled={enabled} onToggle={toggle} />
        </div>
        <ChainGraph detail={d} enabled={enabled} />
        {d.truncated && <p className="muted">Showing the 50 shortest chains.</p>}
      </section>

      {d.usage && <CodeUsage usage={d.usage} detail={d} />}

      <div className="relations">
        <Relations title="Depends on it" empty="Nothing depends on it." edges={d.dependents} side="from" nodes={d.nodes} />
        <Relations title="It depends on" empty="It has no dependencies." edges={d.dependencies} side="to" nodes={d.nodes} />
        <Peers detail={d} />
      </div>
    </article>
  )
}

/** One sentence answering "did I ask for this?". */
function Origin({ detail: d }: { detail: PackageDetail }) {
  const declaring = new Set<string>()
  const through = new Set<string>()
  for (const e of d.dependents) {
    const n = d.nodes[e.from]
    if (n) (n.kind === 'workspace' ? declaring : through).add(n.kind === 'workspace' ? n.label : n.name)
  }
  const list = (set: Set<string>) => {
    const items = [...set].sort()
    const head = items.slice(0, 3)
    if (items.length > 3) return `${head.join(', ')} and ${items.length - 3} more`
    return head.length > 1 ? `${head.slice(0, -1).join(', ')} and ${head[head.length - 1]}` : (head[0] ?? '')
  }
  if (declaring.size > 0) {
    return (
      <>
        You declare it in <strong>{list(declaring)}</strong>
        {through.size > 0 ? `, and ${list(through)} ${through.size === 1 ? 'uses' : 'use'} it too.` : '.'}
      </>
    )
  }
  if (through.size > 0) {
    return (
      <>
        You did not declare it. It came with <strong>{list(through)}</strong>.
      </>
    )
  }
  return <>Nothing depends on it.</>
}

function Relations({ title, empty, edges, side, nodes }: { title: string; empty: string; edges: EdgeRef[]; side: 'from' | 'to'; nodes: Record<string, NodeRef> }) {
  // One row per related node and kind, even when several instances share it.
  const rows = new Map<string, { node: NodeRef; kind: Kind; alias?: string; specifier?: string }>()
  for (const e of edges) {
    const node = nodes[e[side]]
    if (!node) continue
    rows.set(`${node.label}|${e.kind}`, { node, kind: e.kind, alias: e.alias, specifier: e.specifier })
  }
  const sorted = [...rows.values()].sort((a, b) => a.node.label.localeCompare(b.node.label))
  return (
    <section className="relation">
      <h2>
        {title} <span className="muted">{sorted.length}</span>
      </h2>
      {sorted.length === 0 ? (
        <p className="muted">{empty}</p>
      ) : (
        <ul>
          {sorted.map(({ node, kind, alias, specifier }) => (
            <li key={`${node.label}|${kind}`}>
              <KindMark kind={kind} />
              {node.kind === 'workspace' ? (
                <span className="workspace-name">{node.label}</span>
              ) : (
                <Link to={{ view: 'package', name: node.name, version: node.version }} className="pkg">
                  {node.label}
                </Link>
              )}
              {alias && <span className="muted"> as {alias}</span>}
              {specifier && <span className="muted mono"> {specifier}</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function Peers({ detail }: { detail: PackageDetail }) {
  const peers = Object.entries(detail.peers ?? {}).sort(([a], [b]) => a.localeCompare(b))
  const optional = new Set(detail.optionalPeers ?? [])
  return (
    <section className="relation">
      <h2>
        Expects from its host <span className="muted">{peers.length}</span>
      </h2>
      {peers.length === 0 ? (
        <p className="muted">It declares no peer dependencies.</p>
      ) : (
        <ul>
          {peers.map(([peer, range]) => (
            <li key={peer}>
              <KindMark kind="peer" />
              <span className="pkg">{peer}</span> <span className="mono muted">{range}</span>
              {optional.has(peer) && <span className="muted"> (optional)</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
