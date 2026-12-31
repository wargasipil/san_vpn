// The plain helpers: formatting, the idle rule and the join checks.
import { describe, expect, it } from 'vitest'
import { formatBytes, lastSeen, relayLabel, sshLine } from './format'
import { checkIdle } from './screens/settings/idle'
import { checkJoin } from './screens/join/validate'

describe('helpers', () => {
  it('formats relays, bytes and ssh lines', () => {
    expect(relayLabel('https://sanvpn-x.a.run.app')).toBe('Cloud Run')
    expect(relayLabel('https://relay.example.net:8443/')).toBe('relay.example.net')
    expect(formatBytes(999, 'en')).toBe('999 B')
    expect(formatBytes(1_200_000, 'en')).toBe('1.2 MB')
    expect(formatBytes(1_200_000, 'id')).toBe('1,2 MB')
    expect(sshLine('heris', 'office.vpn')).toBe('ssh heris@office.vpn')
    expect(sshLine(' ', 'office.vpn')).toBe('ssh office.vpn')
  })

  it('says when a member was last seen', () => {
    const now = new Date('2026-12-31T12:00:00Z')
    expect(lastSeen(undefined, now)).toEqual({ key: 'members.neverSeen' })
    expect(lastSeen('2026-12-31T11:30:00Z', now)).toEqual({ key: 'members.seenMin', n: 30 })
    expect(lastSeen('2026-12-31T09:00:00Z', now)).toEqual({ key: 'members.seenHours', n: 3 })
    expect(lastSeen('2026-12-29T12:00:00Z', now)).toEqual({ key: 'members.seenDays', n: 2 })
  })

  it('keeps the idle rule: 0, or at least 30 s', () => {
    expect(checkIdle('0')).toEqual({ ok: true, seconds: 0 })
    expect(checkIdle('30')).toEqual({ ok: true, seconds: 30 })
    expect(checkIdle('29')).toEqual({ ok: false, problem: 'min' })
    expect(checkIdle('1')).toEqual({ ok: false, problem: 'min' })
    expect(checkIdle('-5')).toEqual({ ok: false, problem: 'whole' })
    expect(checkIdle('1.5')).toEqual({ ok: false, problem: 'whole' })
    expect(checkIdle('')).toEqual({ ok: false, problem: 'whole' })
  })

  it('checks an invite and a profile before joining', () => {
    expect(checkJoin('sanvpn1_x', '', [])).toBeNull()
    expect(checkJoin('sanvpn1_x', 'Office', [])?.key).toBe('join.badProfile')
    expect(checkJoin('sanvpn1_x', '', ['default'])?.key).toBe('join.needProfile')
    expect(checkJoin('sanvpn1_x', 'default', ['default'])?.key).toBe('join.takenProfile')
    expect(checkJoin('', 'lab', [])?.key).toBe('join.needInvite')
  })
})
