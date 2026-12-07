import { useEffect, useState } from 'react'

export type Route = { view: 'overview' } | { view: 'package'; name: string; version?: string }

function parse(): Route {
  const q = new URLSearchParams(window.location.search)
  const name = q.get('package')
  return name ? { view: 'package', name, version: q.get('version') ?? undefined } : { view: 'overview' }
}

export function href(route: Route): string {
  if (route.view === 'overview') return '/'
  const q = new URLSearchParams({ package: route.name })
  if (route.version) q.set('version', route.version)
  return `/?${q.toString()}`
}

export function navigate(route: Route): void {
  history.pushState(null, '', href(route))
  window.dispatchEvent(new PopStateEvent('popstate'))
  window.scrollTo(0, 0)
}

export function useRoute(): Route {
  const [route, setRoute] = useState(parse)
  useEffect(() => {
    const onPop = () => setRoute(parse())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  return route
}
