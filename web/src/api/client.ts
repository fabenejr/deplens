import { useEffect, useState } from 'react'
import type { APIError } from './types'

const SESSION_SLOT = 'deplens.session'

// deplens opens the UI with the session token in the URL fragment, which the
// browser never sends to a server. Keep it for this tab and clean the URL.
function takeTokenFromHash(): boolean {
  const match = /(?:^#|&)token=([0-9a-f]{64})/.exec(window.location.hash)
  if (!match?.[1]) return false
  sessionStorage.setItem(SESSION_SLOT, match[1])
  history.replaceState(history.state, '', window.location.pathname + window.location.search)
  return true
}

export function initToken(): void {
  takeTokenFromHash()
  // Pasting the printed URL into an open tab only changes the hash: reload with the new session.
  window.addEventListener('hashchange', () => {
    if (takeTokenFromHash()) window.location.reload()
  })
}

export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T>(path: string, params: Record<string, string | undefined> = {}): Promise<T> {
  const query = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) query.set(k, v)
  const qs = query.toString()
  const res = await fetch(`/api/${path}${qs ? `?${qs}` : ''}`, {
    headers: { Authorization: `Bearer ${sessionStorage.getItem(SESSION_SLOT) ?? ''}` },
  })
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as APIError | null
    throw new ApiError(res.status, body?.error ?? `Request failed with status ${res.status}`)
  }
  return (await res.json()) as T
}

export type Loadable<T> = { status: 'loading' } | { status: 'error'; error: ApiError } | { status: 'ready'; data: T }

// useApi fetches path whenever path or params change. Stale responses are ignored.
export function useApi<T>(path: string, params: Record<string, string | undefined> = {}): Loadable<T> {
  const key = path + JSON.stringify(params)
  const [state, setState] = useState<{ key: string; value: Loadable<T> }>({ key, value: { status: 'loading' } })
  useEffect(() => {
    let live = true
    api<T>(path, params)
      .then((data) => live && setState({ key, value: { status: 'ready', data } }))
      .catch((e: unknown) => {
        const error = e instanceof ApiError ? e : new ApiError(0, 'deplens is not responding. Is the deplens command still running?')
        if (live) setState({ key, value: { status: 'error', error } })
      })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return state.key === key ? state.value : { status: 'loading' }
}
