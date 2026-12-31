// An in-memory VpnApi for the tests and the browser preview (`npm run
// dev:fake`). It follows the Go side's rules and words where the screens
// depend on them: one network up at a time, `elsewhere` while another process
// runs one, the idle time's minimum, a profile joined once. It is never part
// of the built app: main.tsx imports it only in the `fake` mode.
import { sampleInvite, sampleLogs, sampleMembers, sampleNetworks } from './fakeData'
import type { Info, Network, Status, Update, VpnApi } from './types'

export type Scenario = 'normal' | 'empty' | 'connected' | 'elsewhere' | 'service' | 'notadmin'
export const scenarios: readonly Scenario[] = ['normal', 'empty', 'connected', 'elsewhere', 'service', 'notadmin']

export interface FakeOptions {
  scenario?: Scenario
  // delayMs makes every call take that long, to see the busy states.
  delayMs?: number
}

export interface FakeApi extends VpnApi {
  // calls lists every call with its arguments, oldest first.
  calls: [string, ...unknown[]][]
  // failNext makes the next call of a method reject with that Go error text.
  failNext: Partial<Record<keyof VpnApi, string>>
}

type Elsewhere = { profile: string; pid: number; service?: string }

export function createFakeApi({ scenario = 'normal', delayMs = 0 }: FakeOptions = {}): FakeApi {
  let nets: Network[] = scenario === 'empty' ? [] : sampleNetworks.map((n) => ({ ...n }))
  let current = nets[0]?.profile ?? ''
  let here: string | null = scenario === 'connected' ? 'default' : null
  let hereState = 'connected'
  let elsewhere: Elsewhere | null =
    scenario === 'elsewhere' ? { profile: 'default', pid: 4242 } : scenario === 'service' ? { profile: 'home', pid: 912, service: 'san_vpn-home' } : null
  const elevated = scenario !== 'notadmin'
  const listeners = new Set<(s: Status) => void>()
  const calls: [string, ...unknown[]][] = []
  const failNext: FakeApi['failNext'] = {}

  const wait = () => new Promise<void>((resolve) => setTimeout(resolve, delayMs))
  // call records a call, waits, then fails if asked to or runs body.
  async function call<T>(name: keyof VpnApi, args: unknown[], body: () => T): Promise<T> {
    calls.push([name, ...args])
    if (delayMs > 0) await wait()
    const fail = failNext[name]
    if (fail !== undefined) {
      delete failNext[name]
      throw new Error(fail)
    }
    return body()
  }
  const emit = () => listeners.forEach((l) => l(status()))
  const find = (profile: string) => {
    const n = nets.find((x) => x.profile === profile)
    if (!n) throw new Error(nets.length === 0 ? 'this machine has not joined a network yet; join one with an invite first' : `profile "${profile}" has not joined a network`)
    return n
  }
  const listed = (): Network[] =>
    nets.map((n) => ({
      ...n,
      current: n.profile === current,
      here: n.profile === here,
      running: n.profile === here || n.profile === elsewhere?.profile,
    }))

  function running(n: Network, state: string): Status {
    const now = new Date()
    const others = sampleMembers(n, now)
    const ip = n.address.split('/')[0]
    const self = { name: n.name, fqdn: `${n.name}.${n.domain}`, ip, self: true, online: state === 'connected', asleep: false, rxBytes: 0, txBytes: 0 }
    return {
      state,
      profile: n.profile,
      name: n.name,
      address: n.address,
      network: n.network,
      relay: n.relay,
      since: now.toISOString(),
      idleSeconds: n.idleSeconds,
      domain: n.domain,
      dns: n.names ? `${n.network.split('.').slice(0, 3).join('.')}.254` : undefined,
      members: [self, ...others],
      online: others.filter((m) => m.online).length,
      rxBytes: 8_400_000,
      txBytes: 1_200_000,
    }
  }

  function status(): Status {
    if (here) return running(find(here), hereState)
    if (elsewhere) {
      return { ...running(find(elsewhere.profile), 'connected'), state: 'elsewhere', pid: elsewhere.pid, service: elsewhere.service }
    }
    const n = nets.find((x) => x.profile === current)
    const s: Status = { state: 'stopped', profile: current, name: '', address: '', network: '', relay: '', idleSeconds: 0, domain: '', members: [], online: 0, rxBytes: 0, txBytes: 0 }
    return n ? { ...s, name: n.name, address: n.address, network: n.network, relay: n.relay, idleSeconds: n.idleSeconds, domain: n.domain } : s
  }

  function down() {
    here = null
    emit()
  }

  return {
    calls,
    failNext,
    info: () => call('info', [], (): Info => ({ version: 'v0.9.0', elevated, stateDir: 'C:\\ProgramData\\san_vpn' })),
    networks: () => call('networks', [], listed),
    status: () => call('status', [], status),
    onStatus(callback) {
      listeners.add(callback)
      return () => listeners.delete(callback)
    },
    use: (profile) =>
      call('use', [profile], () => {
        find(profile)
        current = profile
        emit()
      }),
    join: (invite, profile) =>
      call('join', [invite, profile], () => {
        if (!invite.startsWith('sanvpn1_')) throw new Error('not a san_vpn invite: expected it to start with "sanvpn1_"')
        // An invite with "used" in it stands for one the relay refuses.
        if (invite.includes('used')) throw new Error('join: the relay refused the invite: it was used already')
        const p = profile || current || 'default'
        if (!/^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$/.test(p)) throw new Error(`profile "${p}": use lowercase letters, digits and hyphens, at most 32`)
        const taken = nets.find((x) => x.profile === p)
        if (taken) throw new Error(`profile "${p}" already joined as "${taken.name}" (${taken.address.split('/')[0]}); leave it first, or join under another profile name`)
        const k = nets.length + 90
        const n: Network = { ...sampleNetworks[0], profile: p, address: `10.${k}.0.7/24`, network: `10.${k}.0.0/24`, relay: `https://relay-${p}.example.net`, idleSeconds: 0 }
        nets = [...nets, n]
        if (!current) current = p
        emit()
        return listed().find((x) => x.profile === p)!
      }),
    leave: (profile) =>
      call('leave', [profile], () => {
        find(profile)
        if (elsewhere?.profile === profile) {
          throw new Error(
            elsewhere.service
              ? `profile "${profile}" runs as a service; remove it first with: san_vpn service uninstall --profile ${profile}`
              : `san_vpn up is running on profile "${profile}" (pid ${elsewhere.pid}); stop it first`,
          )
        }
        if (here === profile) here = null
        nets = nets.filter((x) => x.profile !== profile)
        if (current === profile) current = nets[0]?.profile ?? ''
        emit()
      }),
    connect: (profile) =>
      call('connect', [profile], () => {
        const p = profile || current
        find(p)
        if (here) throw new Error(`profile "${here}" is up; disconnect it first, one network is up at a time`)
        if (!elevated) throw new Error('bringing a network up needs administrator rights: open San VPN as an administrator')
        if (elsewhere) throw new Error(`san_vpn up is running on profile "${elsewhere.profile}" (pid ${elsewhere.pid}); stop it first, one network is up at a time`)
        here = p
        hereState = delayMs > 0 ? 'connecting' : 'connected'
        emit()
        if (delayMs > 0) setTimeout(() => ((hereState = 'connected'), emit()), delayMs * 2)
      }),
    disconnect: () => call('disconnect', [], down),
    setIdle: (profile, seconds) =>
      call('setIdle', [profile, seconds], () => {
        if (seconds < 0 || (seconds > 0 && seconds < 30)) throw new Error(`idle ${seconds} s: at least 30 s, or 0 to stay connected`)
        find(profile).idleSeconds = seconds
        emit()
      }),
    setNames: (profile, on) =>
      call('setNames', [profile, on], () => {
        find(profile).names = on
        emit()
      }),
    pingRelay: (profile) => call('pingRelay', [profile], () => (find(profile || current), profile === 'home' ? 21 : 38)),
    checkUpdate: () =>
      call('checkUpdate', [], (): Update => ({
        current: 'v0.9.0',
        latest: 'v0.9.1',
        newer: true,
        local: false,
        url: 'https://github.com/wargasipil/san_vpn/releases/tag/v0.9.1',
      })),
    logs: () => call('logs', [], () => [...sampleLogs]),
    readClipboard: () => call('readClipboard', [], () => sampleInvite),
    openUrl: (url) =>
      call('openUrl', [url], () => {
        window.open(url, '_blank', 'noopener')
      }),
  }
}

// scenarioFrom reads ?scenario=... for the preview; anything else is normal.
export function scenarioFrom(search: string): Scenario {
  const s = new URLSearchParams(search).get('scenario')
  return (scenarios as readonly string[]).includes(s ?? '') ? (s as Scenario) : 'normal'
}
