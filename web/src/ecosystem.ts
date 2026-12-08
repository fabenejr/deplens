import { createContext, useContext } from 'react'
import type { Overview } from './api/types'

/** What the repository's ecosystem has, so the UI leaves out the rest (ADR-0022). */
export type EcosystemContextValue = Pick<Overview, 'ecosystem' | 'capabilities'>

export const EcosystemContext = createContext<EcosystemContextValue | null>(null)

export function useEcosystem(): EcosystemContextValue {
  const value = useContext(EcosystemContext)
  if (!value) throw new Error('useEcosystem needs an EcosystemContext')
  return value
}
