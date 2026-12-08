import { useApi } from './api/client'
import type { Overview as OverviewData } from './api/types'
import { AISettings } from './components/AISettings'
import { Focus } from './components/Focus'
import { Link } from './components/Link'
import { Overview } from './components/Overview'
import { PlanView } from './components/PlanView'
import { Search } from './components/Search'
import { ErrorNote, Loading } from './components/Status'
import { EcosystemContext } from './ecosystem'
import { useRoute } from './route'

export function App() {
  const route = useRoute()
  const overview = useApi<OverviewData>('overview')

  const repo = overview.status === 'ready' ? overview.data.root.split(/[\\/]/).filter(Boolean).pop() : undefined

  return (
    <>
      <header className="bar">
        <Link to={{ view: 'overview' }} className="brand">
          deplens
        </Link>
        {overview.status === 'ready' && (
          <p className="repo" title={overview.data.root}>
            {repo} <span>{overview.data.manager}</span>
          </p>
        )}
        <Search example={overview.status === 'ready' && overview.data.ecosystem.id === 'node' ? 'react' : undefined} />
        {overview.status === 'ready' && overview.data.capabilities.explain && (
          <Link to={{ view: 'ai' }} className="bar-link">
            AI settings
          </Link>
        )}
      </header>

      <main>
        {overview.status !== 'ready' ? (
          <div className="page">
            {overview.status === 'loading' && <Loading />}
            {overview.status === 'error' && <ErrorNote error={overview.error} />}
          </div>
        ) : (
          <EcosystemContext value={overview.data}>
            {route.view === 'ai' ? (
              <div className="page">
                <AISettings />
              </div>
            ) : route.view === 'package' ? (
              <div className="page">
                <Focus key={route.name + (route.version ?? '')} name={route.name} version={route.version} />
              </div>
            ) : route.view === 'plan' ? (
              <div className="page">
                <PlanView key={route.id} id={route.id} />
              </div>
            ) : (
              <Overview overview={overview.data} />
            )}
          </EcosystemContext>
        )}
      </main>
    </>
  )
}
