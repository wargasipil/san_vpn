// Components get the VpnApi from here, so tests and the preview can hand
// them the fake.
import { createContext, useContext, type ReactNode } from 'react'
import type { VpnApi } from './types'

const ApiContext = createContext<VpnApi | null>(null)

export function ApiProvider({ api, children }: { api: VpnApi; children: ReactNode }) {
  return <ApiContext.Provider value={api}>{children}</ApiContext.Provider>
}

export function useApi(): VpnApi {
  const api = useContext(ApiContext)
  if (!api) throw new Error('useApi: no ApiProvider above')
  return api
}
