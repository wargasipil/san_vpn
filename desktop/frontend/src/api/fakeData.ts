// Sample data for the fake backend: two networks and the members of a
// running one, like the Android app's screenshots.
import type { Member, Network } from './types'

export const sampleNetworks: Network[] = [
  {
    profile: 'default',
    name: 'heris-pc',
    address: '10.77.0.5/24',
    network: '10.77.0.0/24',
    relay: 'https://sanvpn-office-x7k2.a.run.app',
    domain: 'vpn',
    current: true,
    running: false,
    here: false,
    idleSeconds: 0,
    names: true,
  },
  {
    profile: 'home',
    name: 'heris-pc',
    address: '10.88.0.3/24',
    network: '10.88.0.0/24',
    relay: 'https://relay.example.net',
    domain: 'home',
    current: false,
    running: false,
    here: false,
    idleSeconds: 300,
    names: true,
  },
]

// sampleMembers lists the other members of n's network.
export function sampleMembers(n: Network, now: Date): Member[] {
  const base = n.address.split('.').slice(0, 3).join('.')
  const hoursAgo = (h: number) => new Date(now.getTime() - h * 3600_000).toISOString()
  const m = (name: string, last: number, online: boolean, asleep = false, seen = hoursAgo(0)): Member => ({
    name,
    fqdn: `${name}.${n.domain}`,
    ip: `${base}.${last}`,
    self: false,
    online,
    asleep,
    lastHandshake: seen,
    rxBytes: online ? 2_100_000 : 0,
    txBytes: online ? 300_000 : 0,
  })
  return [
    m('office', 1, true),
    m('home', 2, true),
    m('build-pc', 4, true),
    m('vps-sg', 3, false, true),
    m('laptop', 6, false, false, hoursAgo(2)),
  ]
}

export const sampleLogs = [
  'INFO connecting profile=default name=heris-pc relay=https://sanvpn-office-x7k2.a.run.app',
  'INFO tunnel up interface=san_vpn address=10.77.0.5/24',
  'INFO connected to the relay',
]

export const sampleInvite = 'sanvpn1_eyJyZWxheSI6Imh0dHBzOi8vcmVsYXkuZXhhbXBsZS5uZXQifQ'
