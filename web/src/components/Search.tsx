import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { api } from '../api/client'
import type { SearchHit } from '../api/types'
import { navigate } from '../route'

export function Search({ example }: { example?: string }) {
  const [q, setQ] = useState('')
  const [hits, setHits] = useState<SearchHit[]>([])
  const [active, setActive] = useState(0)
  const [open, setOpen] = useState(false)
  const listId = useId()
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!q.trim()) {
      setHits([])
      return
    }
    let live = true
    const t = setTimeout(() => {
      api<SearchHit[]>('search', { q })
        .then((h) => live && (setHits(h), setActive(0)))
        .catch(() => live && setHits([]))
    }, 120)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [q])

  // "/" focuses the search from anywhere.
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === '/' && document.activeElement?.tagName !== 'INPUT') {
        e.preventDefault()
        input.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const choose = (hit: SearchHit | undefined) => {
    if (!hit) return
    navigate({ view: 'package', name: hit.name })
    setQ('')
    setOpen(false)
    input.current?.blur()
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') setActive((a) => Math.min(a + 1, hits.length - 1))
    else if (e.key === 'ArrowUp') setActive((a) => Math.max(a - 1, 0))
    else if (e.key === 'Enter') choose(hits[active])
    else if (e.key === 'Escape') setOpen(false)
    else return
    e.preventDefault()
  }

  const showList = open && hits.length > 0
  return (
    <div className="search">
      <label htmlFor={`${listId}-input`} className="visually-hidden">
        Find a package
      </label>
      <input
        id={`${listId}-input`}
        ref={input}
        type="search"
        placeholder={example ? `Find a package, like ${example}` : 'Find a package'}
        value={q}
        autoComplete="off"
        spellCheck={false}
        role="combobox"
        aria-expanded={showList}
        aria-controls={listId}
        aria-activedescendant={showList ? `${listId}-${active}` : undefined}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 120)}
        onKeyDown={onKeyDown}
      />
      <kbd aria-hidden="true">/</kbd>
      {showList && (
        <ul id={listId} role="listbox" className="search-results">
          {hits.map((h, i) => (
            <li
              key={h.name}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              onMouseDown={(e) => {
                e.preventDefault()
                choose(h)
              }}
              onMouseEnter={() => setActive(i)}
            >
              <span className="pkg">{h.name}</span>
              <span className="muted">
                {h.versions.join(', ')}
                {h.direct ? '' : ', transitive'}
              </span>
            </li>
          ))}
        </ul>
      )}
      {open && q.trim() !== '' && hits.length === 0 && <p className="search-empty">No installed package matches “{q}”.</p>}
    </div>
  )
}
