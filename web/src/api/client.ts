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

function authHeader(): string {
  return `Bearer ${sessionStorage.getItem(SESSION_SLOT) ?? ''}`
}

async function read<T>(res: Response): Promise<T> {
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as APIError | null
    throw new ApiError(res.status, body?.error ?? `Request failed with status ${res.status}`)
  }
  return (await res.json()) as T
}

export async function api<T>(path: string, params: Record<string, string | undefined> = {}): Promise<T> {
  const query = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) query.set(k, v)
  const qs = query.toString()
  return read<T>(await fetch(`/api/${path}${qs ? `?${qs}` : ''}`, { headers: { Authorization: authHeader() } }))
}

/** POSTs JSON. The server also checks the browser-set Origin header (ADR-0014). */
export async function apiPost<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(`/api/${path}`, {
    method: 'POST',
    headers: { Authorization: authHeader(), 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  return read<T>(res)
}

/** Wraps fetch failures (server stopped) in an ApiError. */
export function asApiError(e: unknown): ApiError {
  return e instanceof ApiError ? e : new ApiError(0, 'deplens is not responding. Is the deplens command still running?')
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
        if (live) setState({ key, value: { status: 'error', error: asApiError(e) } })
      })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return state.key === key ? state.value : { status: 'loading' }
}
