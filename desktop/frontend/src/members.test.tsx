// Members: each member's state and address, and the ssh line with the SSH
// user kept in localStorage.
import { screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { sshUserKey } from './screens/members/useSshUser'
import { renderApp } from './test/render'

async function openMembers(user: ReturnType<typeof renderApp>['user']) {
  await user.click(await screen.findByRole('tab', { name: 'Members' }))
  return screen.findByRole('list', { name: 'Members of Cloud Run' })
}

describe('members', () => {
  it('asks to connect while the network is down', async () => {
    const { user } = renderApp()
    await user.click(await screen.findByRole('tab', { name: 'Members' }))
    expect(await screen.findByText('Connect to see who is online')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Open Connect' }))
    expect(await screen.findByRole('button', { name: 'Connect' })).toBeTruthy()
  })

  it('lists the members with their state and address', async () => {
    const { user } = renderApp({ scenario: 'connected' })
    const list = await openMembers(user)
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(6)
    expect(rows[0].textContent).toContain('heris-pc (this machine)')
    expect(rows[1].textContent).toContain('office')
    expect(rows[1].textContent).toContain('10.77.0.1 · office.vpn')
    expect(rows[1].textContent).toContain('Online')
    expect(rows[4].textContent).toContain('vps-sg')
    expect(rows[4].textContent).toContain('Asleep')
    expect(rows[5].textContent).toContain('last seen 2 h ago')
    expect(rows[5].textContent).toContain('Offline')
    expect(screen.getByText('3 of 5 online')).toBeTruthy()
  })

  it('builds the ssh line from the SSH user and the picked member', async () => {
    const { user } = renderApp({ scenario: 'connected' })
    const list = await openMembers(user)
    expect(screen.getByTestId('ssh-line').textContent).toContain('ssh office.vpn')

    await user.type(screen.getByRole('textbox', { name: 'SSH user' }), 'heris')
    expect(screen.getByTestId('ssh-line').textContent).toContain('ssh heris@office.vpn')
    expect(localStorage.getItem(sshUserKey)).toBe('heris')

    await user.click(within(list).getByRole('button', { name: /^home/ }))
    expect(screen.getByTestId('ssh-line').textContent).toContain('ssh heris@home.vpn')
    expect(within(list).getByRole('button', { name: /^home/ }).getAttribute('aria-pressed')).toBe('true')
  })

  it('remembers the SSH user', async () => {
    localStorage.setItem(sshUserKey, 'root')
    const { user } = renderApp({ scenario: 'connected' })
    await openMembers(user)
    expect(screen.getByTestId('ssh-line').textContent).toContain('ssh root@office.vpn')
  })
})
