// useRelayPing measures the round trip to profile's relay (the Go side times
// the second of two requests), again whenever the state changes. It is
// undefined while measuring and null when the relay did not answer.
import { useEffect, useState } from 'react'
import { useApi } from '../../api/context'

export function useRelayPing(profile: string, state: string): number | null | undefined {
  const api = useApi()
  const [ms, setMs] = useState<number | null | undefined>(undefined)
  useEffect(() => {
    let live = true
    setMs(undefined)
    api.pingRelay(profile).then(
      (v) => live && setMs(v),
      () => live && setMs(null),
    )
    return () => {
      live = false
    }
  }, [api, profile, state])
  return ms
}
