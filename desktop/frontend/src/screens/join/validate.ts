// The checks Join makes before asking the Go side, which checks them again.
import type { AppKey } from '../../i18n/messages'

export const invitePrefix = 'sanvpn1_'

// profilePattern is state.ValidProfile's rule.
const profilePattern = /^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$/

export interface JoinProblem {
  field: 'invite' | 'profile'
  key: AppKey
  vars?: Record<string, string>
}

// checkJoin finds the first problem with an invite and profile name, given
// the profiles this machine has; null when there is none.
export function checkJoin(invite: string, profile: string, taken: string[]): JoinProblem | null {
  const text = invite.trim()
  if (!text) return { field: 'invite', key: 'join.needInvite' }
  if (!text.startsWith(invitePrefix)) return { field: 'invite', key: 'join.badPrefix', vars: { prefix: invitePrefix } }
  const name = profile.trim()
  if (!name) return taken.length > 0 ? { field: 'profile', key: 'join.needProfile' } : null
  if (!profilePattern.test(name)) return { field: 'profile', key: 'join.badProfile' }
  if (taken.includes(name)) return { field: 'profile', key: 'join.takenProfile', vars: { profile: name } }
  return null
}
