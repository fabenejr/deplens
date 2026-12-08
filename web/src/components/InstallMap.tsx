import { useMemo, useState } from 'react'
import { useApi } from '../api/client'
import type { InstalledPackage, Overview } from '../api/types'
import { navigate } from '../route'
import { ErrorNote, Loading } from './Status'

const PROBLEM_WORDS: Record<InstalledPackage['problems'][number], string> = {
  drift: 'versions differ between workspaces',
  duplicate: 'installed more than once',
  peer: 'broken peer requirement',
  deprecated: 'deprecated',
  undeclared: 'imported without being declared',
}

function tone(p: InstalledPackage) {
  const broken = p.problems.some((x) => x !== 'duplicate')
  const classes = ['cell', p.direct ? 'cell-direct' : 'cell-came']
  if (broken) classes.push('cell-broken')
  else if (p.problems.length > 0) classes.push('cell-twice')
  return classes.join(' ')
}

/**
 * The opening view: one square for every installed name@version, the ones a
 * workspace declares first. Picking a workspace shows what it ends up installing.
 */
export function InstallMap({ overview }: { overview: Overview }) {
  const res = useApi<InstalledPackage[]>('packages')
  const [picked, setPicked] = useState<number | null>(null)
  const [hover, setHover] = useState<InstalledPackage | null>(null)
  const all = res.status === 'ready' ? res.data : null
  // Declared packages first, so the proportion reads at a glance.
  const cells = useMemo(() => (all ? [...all].sort((a, b) => Number(b.direct) - Number(a.direct)) : []), [all])

  const chosen = cells.filter((p) => p.direct).length
  const came = cells.length - chosen
  const perWorkspace = useMemo(() => overview.workspaces.map((_, i) => cells.filter((p) => p.workspaces.includes(i)).length), [overview.workspaces, cells])
  const shown = picked === null ? cells.length : (perWorkspace[picked] ?? 0)
  // Memoized so that pointing at a square does not redraw thousands of them.
  const squares = useMemo(
    () =>
      cells.map((p) => (
        <span
          key={`${p.name}@${p.version}`}
          className={picked === null || p.workspaces.includes(picked) ? tone(p) : `${tone(p)} cell-out`}
          onMouseEnter={() => setHover(p)}
          onClick={() => navigate({ view: 'package', name: p.name, version: p.version })}
        />
      )),
    [cells, picked],
  )
  const size = cells.length > 1200 ? 'dense' : cells.length > 400 ? 'medium' : 'roomy'

  return (
    <header className="hero">
      <div className="hero-inner">
        <div className="hero-copy">
          <h1>
            {all === null ? (
              'Reading your dependencies…'
            ) : (
              <>
                You chose {chosen} {chosen === 1 ? 'package' : 'packages'}.
                <br />
                {came === 0 ? 'Nothing else came with them.' : `${came} more came with them.`}
              </>
            )}
          </h1>
          <p className="hero-scope">
            {overview.counts.workspaces} {overview.counts.workspaces === 1 ? 'workspace' : 'workspaces'} and {overview.counts.edges} dependency links in your {overview.manager} lockfile
            {overview.codeScanned ? `, imported by ${overview.counts.sourceFiles} source ${overview.counts.sourceFiles === 1 ? 'file' : 'files'}.` : '.'}
          </p>
        </div>

        {res.status === 'loading' && <Loading />}
        {res.status === 'error' && <ErrorNote error={res.error} />}
        {all !== null && (
          <>
            <div className="map-filter" role="group" aria-label="Show what one workspace installs">
              <button type="button" aria-pressed={picked === null} onClick={() => setPicked(null)}>
                Everything <span>{cells.length}</span>
              </button>
              {overview.workspaces.map((w, i) => (
                <button key={w.id} type="button" aria-pressed={picked === i} onClick={() => setPicked(picked === i ? null : i)} title={w.path === '.' ? 'repository root' : w.path}>
                  {w.label} <span>{perWorkspace[i]}</span>
                </button>
              ))}
            </div>

            {/* A pointer shortcut: search and the lists below reach the same pages by keyboard. */}
            <div
              className={`map map-${size}`}
              role="img"
              aria-label={`${shown} installed packages, ${chosen} of all declared by a workspace`}
              onMouseLeave={() => setHover(null)}
            >
              {squares}
            </div>

            <div className="map-foot">
              <p className="map-readout">
                {hover ? (
                  <>
                    <span className="mono">
                      {hover.name}@{hover.version}
                    </span>{' '}
                    {hover.direct ? 'declared by you' : 'came with another package'}
                    {hover.problems.length > 0 && <strong>, {hover.problems.map((x) => PROBLEM_WORDS[x]).join(', ')}</strong>}
                  </>
                ) : (
                  'Each square is an installed package. Point at one to name it, click to open it.'
                )}
              </p>
              <ul className="map-legend">
                <li>
                  <span className="cell cell-direct" /> declared by you
                </li>
                <li>
                  <span className="cell cell-came" /> came with it
                </li>
                <li>
                  <span className="cell cell-came cell-twice" /> installed twice
                </li>
                <li>
                  <span className="cell cell-came cell-broken" /> needs attention
                </li>
              </ul>
            </div>
          </>
        )}
      </div>
    </header>
  )
}
