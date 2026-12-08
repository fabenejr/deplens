import { Component, lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import type { PackageDetail } from '../api/types'
import { ChainGraph } from './ChainGraph'
import { buildGraph } from './graphModel'
import { KINDS, KindFilter, type Kind } from './kinds'

// three.js is large: it is only downloaded when someone asks for the 3D view.
const ChainGraph3D = lazy(() => import('./ChainGraph3D'))

const ALL_KINDS = new Set<Kind>(KINDS.map((k) => k.kind))

type View = '2d' | '3d'

/** Keeps the view and full screen in the address, so a reload or a shared link keeps them. */
function remember(view: View, full: boolean) {
  const url = new URL(window.location.href)
  if (view === '3d') url.searchParams.set('graph', '3d')
  else url.searchParams.delete('graph')
  if (full) url.searchParams.set('full', '1')
  else url.searchParams.delete('full')
  history.replaceState(history.state, '', url)
}

class Boundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  render() {
    return this.state.failed ? <p className="graph-message">The 3D view could not start in this browser. Use the 2D view.</p> : this.props.children
  }
}

/** Why the package is installed, flat or in space, inline or filling the screen. */
export function GraphPanel({ detail }: { detail: PackageDetail }) {
  const [enabled, setEnabled] = useState<Set<Kind>>(ALL_KINDS)
  const [view, setView] = useState<View>(() => (new URLSearchParams(window.location.search).get('graph') === '3d' ? '3d' : '2d'))
  const [full, setFull] = useState(() => new URLSearchParams(window.location.search).has('full'))
  const panel = useRef<HTMLElement>(null)
  const graph = useMemo(() => buildGraph(detail, enabled), [detail, enabled])

  useEffect(() => remember(view, full), [view, full])

  // The panel covers the window; the browser's full screen is asked for on top of that.
  useEffect(() => {
    if (!full) return
    const leave = () => {
      if (!document.fullscreenElement) setFull(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setFull(false)
    }
    document.body.style.overflow = 'hidden'
    document.addEventListener('fullscreenchange', leave)
    window.addEventListener('keydown', onKey)
    return () => {
      document.body.style.overflow = ''
      document.removeEventListener('fullscreenchange', leave)
      window.removeEventListener('keydown', onKey)
      if (document.fullscreenElement) void document.exitFullscreen()
    }
  }, [full])

  const toggleFull = () => {
    // Needs the click itself: browsers refuse full screen otherwise.
    if (!full) panel.current?.requestFullscreen?.().catch(() => {})
    setFull(!full)
  }

  const toggleKind = (k: Kind) =>
    setEnabled((prev) => {
      const next = new Set(prev)
      if (next.has(k)) next.delete(k)
      else next.add(k)
      return next
    })

  // Only as tall as the chains need in 2D; space needs room to turn.
  const height = view === '3d' ? 520 : Math.min(560, Math.max(260, graph.height + 96))

  return (
    <section ref={panel} className={full ? 'chains chains-full' : 'chains'} aria-labelledby="chains-title">
      <div className="chains-bar">
        <h2 id="chains-title">
          Why it is installed{full && <span className="mono muted"> {detail.name}</span>}
        </h2>
        <div className="chains-tools">
          <KindFilter enabled={enabled} onToggle={toggleKind} />
          <div className="segmented" role="group" aria-label="Graph view">
            <button type="button" aria-pressed={view === '2d'} onClick={() => setView('2d')}>
              2D
            </button>
            <button type="button" aria-pressed={view === '3d'} onClick={() => setView('3d')}>
              3D
            </button>
          </div>
          <button type="button" className="tool" onClick={toggleFull}>
            {full ? 'Exit full screen' : 'Full screen'}
          </button>
        </div>
      </div>

      {graph.nodes.length === 0 ? (
        <p className="graph-empty">No chain uses only the selected dependency types. Turn more types on above.</p>
      ) : (
        <div className={view === '3d' ? 'graph graph-3d' : 'graph'} style={{ height }} role="group" aria-label={`Dependency chains for ${detail.name}`}>
          {view === '2d' ? (
            // A new size needs a new fit.
            <ChainGraph key={full ? 'full' : 'inline'} graph={graph} />
          ) : (
            <Boundary>
              <Suspense fallback={<p className="graph-message">Loading the 3D view…</p>}>
                <ChainGraph3D graph={graph} />
              </Suspense>
            </Boundary>
          )}
          {graph.hidden > 0 && (
            <p className="graph-note">
              {graph.hidden} chain{graph.hidden === 1 ? '' : 's'} hidden by the type filter.
            </p>
          )}
        </div>
      )}
      {detail.truncated && <p className="muted">Showing the 50 shortest chains.</p>}
    </section>
  )
}
