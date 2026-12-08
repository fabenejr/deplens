import { useEffect, useState } from 'react'

export type Route = { view: 'overview' } | { view: 'ai' } | { view: 'package'; name: string; version?: string } | { view: 'plan'; id: string }

function parse(): Route {
  const q = new URLSearchParams(window.location.search)
  if (q.get('settings') === 'ai') return { view: 'ai' }
  const plan = q.get('plan')
  if (plan) return { view: 'plan', id: plan }
  const name = q.get('package')
  return name ? { view: 'package', name, version: q.get('version') ?? undefined } : { view: 'overview' }
}

export function href(route: Route): string {
  if (route.view === 'overview') return '/'
  if (route.view === 'ai') return '/?settings=ai'
  if (route.view === 'plan') return `/?${new URLSearchParams({ plan: route.id }).toString()}`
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
