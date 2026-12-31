// What the screens read from a Status and the network list.
import type { Network, Status } from '../api/types'

// The states in which this app has a network up (or is bringing one up or
// down); see core.State* in desktop/internal/core/run.go.
const upHere = new Set(['starting', 'connecting', 'connected', 'asleep', 'disconnected', 'stopping'])

export const isUpHere = (status: Status | null | undefined) => !!status && upHere.has(status.state)

export const isElsewhere = (status: Status | null | undefined) => status?.state === 'elsewhere'

// isWorking is a state on its way somewhere: the power button spins.
export const isWorking = (status: Status | null | undefined) =>
  !!status && ['starting', 'connecting', 'disconnected', 'stopping'].includes(status.state)

// pickSelected is the network the screens show: the one this app runs, else
// the current profile, else the first.
export function pickSelected(networks: Network[]): Network | undefined {
  return networks.find((n) => n.here) ?? networks.find((n) => n.current) ?? networks[0]
}

// statusOf is status when it is about network n, else null.
export function statusOf(status: Status | null, n: Network | undefined): Status | null {
  return status && n && status.profile === n.profile ? status : null
}
