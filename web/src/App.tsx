import { useApi } from './api/client'
import type { Overview as OverviewData } from './api/types'
import { Focus } from './components/Focus'
import { Link } from './components/Link'
import { Overview } from './components/Overview'
import { PlanView } from './components/PlanView'
import { Search } from './components/Search'
import { ErrorNote, Loading } from './components/Status'
import { useRoute } from './route'

export function App() {
  const route = useRoute()
  const overview = useApi<OverviewData>('overview')

  return (
    <div className="shell">
      <aside className="rail">
        <Link to={{ view: 'overview' }} className="brand">
          deplens
        </Link>
        {overview.status === 'ready' && (
          <p className="repo" title={overview.data.root}>
            {overview.data.root.split(/[\\/]/).filter(Boolean).pop()}
            <span className="muted">
              {' '}
              {overview.data.manager} lockfile {overview.data.lockfileVersion}
            </span>
          </p>
        )}
        <Search />
        {overview.status === 'ready' && (
          <nav aria-label="Workspaces" className="workspaces">
            <h2>Workspaces</h2>
            <ul>
              {overview.data.workspaces.map((w) => (
                <li key={w.id}>
                  <span className="workspace-name">{w.label}</span>
                  <span className="muted">{w.path === '.' ? 'root' : w.path}</span>
                  <span className="muted direct" title="Direct dependencies">
                    {w.direct}
                  </span>
                </li>
              ))}
            </ul>
          </nav>
        )}
      </aside>

      <main className="main">
        {overview.status === 'loading' && <Loading />}
        {overview.status === 'error' && <ErrorNote error={overview.error} />}
        {overview.status === 'ready' &&
          (route.view === 'package' ? (
            <Focus key={route.name + (route.version ?? '')} name={route.name} version={route.version} />
          ) : route.view === 'plan' ? (
            <PlanView key={route.id} id={route.id} />
          ) : (
            <Overview overview={overview.data} />
          ))}
      </main>
    </div>
  )
}
