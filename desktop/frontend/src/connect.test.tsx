// Connect: the power button in each state, and no Connect while another
// process runs a network.
import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { callsOf, renderApp } from './test/render'

describe('connect', () => {
  it('connects the network shown, then disconnects it', async () => {
    const { api, user } = renderApp()
    const connect = await screen.findByRole('button', { name: 'Connect' })
    expect(connect.getAttribute('aria-pressed')).toBe('false')
    expect((connect as HTMLButtonElement).disabled).toBe(false)
    expect(screen.getByTestId('state').textContent).toBe('Off')

    await user.click(connect)
    const disconnect = await screen.findByRole('button', { name: 'Disconnect' })
    expect(disconnect.getAttribute('aria-pressed')).toBe('true')
    expect(screen.getByTestId('state').textContent).toBe('Connected')
    expect(screen.getByText('Cloud Run · 3 of 5 members online')).toBeTruthy()
    expect(callsOf(api, 'connect')).toEqual([['default']])

    await user.click(disconnect)
    expect(await screen.findByRole('button', { name: 'Connect' })).toBeTruthy()
    expect(screen.getByTestId('state').textContent).toBe('Off')
    expect(callsOf(api, 'disconnect')).toEqual([[]])
  })

  it('shows the relay round trip', async () => {
    renderApp()
    expect(await screen.findByText('38')).toBeTruthy()
    expect(screen.getByText('Relay round trip')).toBeTruthy()
  })

  it('offers no Connect while san_vpn up runs a network, and names its pid', async () => {
    const { api, user } = renderApp({ scenario: 'elsewhere' })
    const note = await screen.findByTestId('elsewhere')
    expect(note.textContent).toContain('san_vpn up runs profile default (pid 4242)')
    expect(screen.queryByRole('button', { name: 'Connect' })).toBeNull()
    const power = screen.getByRole('button', { name: 'Running elsewhere' }) as HTMLButtonElement
    expect(power.disabled).toBe(true)
    expect(screen.getByTestId('state').textContent).toBe('Running elsewhere')
    await user.click(power)
    expect(callsOf(api, 'connect')).toEqual([])
  })

  it('names the service when the service runs a network', async () => {
    renderApp({ scenario: 'service' })
    const note = await screen.findByTestId('elsewhere')
    expect(note.textContent).toContain('The service san_vpn-home runs profile home')
    expect(screen.getByText('san_vpn service stop --profile home')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Connect' })).toBeNull()
  })

  it('shows why Connect failed', async () => {
    const { api, user } = renderApp()
    api.failNext.connect = 'bringing a network up needs administrator rights: open San VPN as an administrator'
    await user.click(await screen.findByRole('button', { name: 'Connect' }))
    expect(await screen.findByText('Connect did not work')).toBeTruthy()
    expect(screen.getByText(/needs administrator rights/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Connect' })).toBeTruthy()
  })

  it('disables Connect when the app is not an administrator', async () => {
    renderApp({ scenario: 'notadmin' })
    expect(await screen.findByText(/not running as an administrator/)).toBeTruthy()
    expect((screen.getByRole('button', { name: 'Connect' }) as HTMLButtonElement).disabled).toBe(true)
  })
})
