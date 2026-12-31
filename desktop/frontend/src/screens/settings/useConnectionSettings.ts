// The Connection card's form: the idle time and names, saved together from
// the kit's save bar. A wrong idle time is shown on its field and nothing is
// sent; an error from the Go side becomes the bar's error toast.
import { countChanges, notify } from '@wargasipil/san-ui-kit'
import { useEffect, useState } from 'react'
import { useApi } from '../../api/context'
import type { Network } from '../../api/types'
import { useText } from '../../i18n/useText'
import { useVpn } from '../../vpn/VpnProvider'
import { checkIdle, minIdleSeconds } from './idle'

export interface ConnectionValues {
  idle: string
  names: boolean
}

export function useConnectionSettings(network: Network) {
  const api = useApi()
  const { t } = useText()
  const { reload } = useVpn()
  const saved: ConnectionValues = { idle: String(network.idleSeconds), names: network.names }
  const [values, setValues] = useState(saved)
  const [idleError, setIdleError] = useState('')

  // Another network, or new saved values: start from them.
  useEffect(() => {
    setValues({ idle: String(network.idleSeconds), names: network.names })
    setIdleError('')
  }, [network.profile, network.idleSeconds, network.names])

  const save = async () => {
    const idle = checkIdle(values.idle)
    if (!idle.ok) {
      setIdleError(idle.problem === 'min' ? t('settings.idleMin', { min: minIdleSeconds }) : t('settings.idleWhole'))
      return
    }
    setIdleError('')
    if (idle.seconds !== network.idleSeconds) await api.setIdle(network.profile, idle.seconds)
    if (values.names !== network.names) await api.setNames(network.profile, values.names)
    await reload()
    notify(t('settings.saved'), 'success')
  }

  return {
    values,
    idleError,
    changes: countChanges(values, saved),
    setIdle: (idle: string) => setValues((v) => ({ ...v, idle })),
    setNames: (names: boolean) => setValues((v) => ({ ...v, names })),
    discard: () => {
      setValues(saved)
      setIdleError('')
    },
    save,
  }
}
