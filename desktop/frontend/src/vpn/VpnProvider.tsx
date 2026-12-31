// The app's live state: the app's info, the networks and the status. It
// loads once, then follows the Go side's status event; screens call reload
// after their own changes (a join, a switch, a setting), which the event
// does not always carry.
import { notify } from '@wargasipil/san-ui-kit'
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useApi } from '../api/context'
import type { Info, Network, Status } from '../api/types'
import { useText } from '../i18n/useText'
import { pickSelected } from './state'

export interface Vpn {
  info: Info | null
  status: Status | null
  // networks is null until the first load ends (and after it failed).
  networks: Network[] | null
  // loading is true while the first load runs.
  loading: boolean
  selected: Network | undefined
  reload(): Promise<void>
}

const VpnContext = createContext<Vpn | null>(null)

export function VpnProvider({ children }: { children: ReactNode }) {
  const api = useApi()
  const { t } = useText()
  const [info, setInfo] = useState<Info | null>(null)
  const [status, setStatus] = useState<Status | null>(null)
  const [networks, setNetworks] = useState<Network[] | null>(null)
  const [loading, setLoading] = useState(true)

  const reload = useCallback(async () => {
    const [ns, st] = await Promise.all([api.networks(), api.status()])
    setNetworks(ns)
    setStatus(st)
  }, [api])

  // load is the first load; a failure leaves the content empty and says so
  // in a toast with Try again.
  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [i] = await Promise.all([api.info(), reload()])
      setInfo(i)
    } catch (error) {
      notify.loadError({ title: t('load.failed'), error, onRetry: () => void load() })
    } finally {
      setLoading(false)
    }
  }, [api, reload, t])

  useEffect(() => {
    void load()
    // Each status event may come with a changed network list (another
    // process switched or brought one up), so read that again too.
    return api.onStatus((st) => {
      setStatus(st)
      api.networks().then(setNetworks, () => {})
    })
    // The first load runs once per api: a language switch (a new t, so a
    // new load) must not redo it.
  }, [api])

  const value = useMemo<Vpn>(
    () => ({ info, status, networks, loading, selected: networks ? pickSelected(networks) : undefined, reload }),
    [info, status, networks, loading, reload],
  )
  return <VpnContext.Provider value={value}>{children}</VpnContext.Provider>
}

export function useVpn(): Vpn {
  const v = useContext(VpnContext)
  if (!v) throw new Error('useVpn: no VpnProvider above')
  return v
}
