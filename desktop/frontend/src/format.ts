// Small formatting helpers shared by the screens.
import type { Lang } from '@wargasipil/san-ui-kit'
import type { AppKey } from './i18n/messages'

// relayLabel names a relay by its host; a Cloud Run relay is "Cloud Run".
export function relayLabel(url: string): string {
  let host = url
  try {
    host = new URL(url).hostname || url
  } catch {
    // not a URL: show it as it is
  }
  return host.endsWith('.run.app') ? 'Cloud Run' : host
}

// hostAddress drops the network length: 10.77.0.5/24 -> 10.77.0.5.
export const hostAddress = (address: string) => address.split('/')[0]

// formatBytes counts in thousands, as the Android app does: 1 200 000 -> 1.2 MB
// (1,2 MB in Indonesian).
export function formatBytes(n: number, lang: Lang): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = n
  let i = 0
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  const digits = i === 0 || v >= 100 ? 0 : 1
  const text = new Intl.NumberFormat(lang === 'id' ? 'id-ID' : 'en-GB', { maximumFractionDigits: digits }).format(v)
  return `${text} ${units[i]}`
}

// sshLine is the command to log in to a member: ssh user@office.vpn, or
// ssh office.vpn while no user is set.
export function sshLine(user: string, address: string): string {
  const u = user.trim()
  return u ? `ssh ${u}@${address}` : `ssh ${address}`
}

// lastSeen says when an offline member was last heard from, as a text key
// and its number.
export function lastSeen(handshake: string | undefined, now: Date): { key: AppKey; n?: number } {
  const t = handshake ? new Date(handshake) : null
  if (!t || Number.isNaN(t.getTime()) || t.getFullYear() < 2000) return { key: 'members.neverSeen' }
  const minutes = Math.floor((now.getTime() - t.getTime()) / 60_000)
  if (minutes < 1) return { key: 'members.seenNow' }
  if (minutes < 60) return { key: 'members.seenMin', n: minutes }
  if (minutes < 24 * 60) return { key: 'members.seenHours', n: Math.floor(minutes / 60) }
  return { key: 'members.seenDays', n: Math.floor(minutes / (24 * 60)) }
}
