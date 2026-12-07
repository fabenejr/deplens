import type { MouseEvent, ReactNode } from 'react'
import { href, navigate, type Route } from '../route'

export function Link({ to, children, className }: { to: Route; children: ReactNode; className?: string }) {
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    navigate(to)
  }
  return (
    <a href={href(to)} onClick={onClick} className={className}>
      {children}
    </a>
  )
}

/** Links to a package given a "name@version" label (scoped names included). */
export function PackageLink({ label, className }: { label: string; className?: string }) {
  const at = label.lastIndexOf('@')
  const name = at > 0 ? label.slice(0, at) : label
  const version = at > 0 ? label.slice(at + 1) : undefined
  return (
    <Link to={{ view: 'package', name, version }} className={className ?? 'pkg'}>
      {label}
    </Link>
  )
}
