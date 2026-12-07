import type { ApiError } from '../api/client'

export function Loading() {
  return <p className="status" role="status">Reading the dependency graph…</p>
}

export function ErrorNote({ error }: { error: ApiError }) {
  const hint =
    error.status === 401
      ? 'This tab has no valid session. Open the URL that the deplens command printed in your terminal.'
      : error.status === 0
        ? 'Start it again with "deplens ui" in the repository.'
        : undefined
  return (
    <div className="error" role="alert">
      <p>{error.message}</p>
      {hint && <p>{hint}</p>}
    </div>
  )
}
