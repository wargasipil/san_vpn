// The network picker: it lists this machine's networks, switches the
// current one, and waits while a network is up here.
import { screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { callsOf, renderApp } from './test/render'

describe('network picker', () => {
  it('switches the current network and the screens follow it', async () => {
    const { api, user } = renderApp()
    const picker = await screen.findByRole('button', { name: 'Network: default' })
    expect(within(screen.getByRole('tabpanel')).getByText('heris-pc.vpn · 10.77.0.5')).toBeTruthy()

    await user.click(picker)
    await user.click(await screen.findByRole('menuitem', { name: /^home/ }))

    expect(await screen.findByRole('button', { name: 'Network: home' })).toBeTruthy()
    expect(callsOf(api, 'use')).toEqual([['home']])
    // Connect now shows home: its address and its relay.
    expect(await screen.findByText('heris-pc.home · 10.88.0.3')).toBeTruthy()
    expect(screen.getByText('relay.example.net')).toBeTruthy()
  })

  it('does not switch while a network is up here', async () => {
    const { api, user } = renderApp({ scenario: 'connected' })
    await user.click(await screen.findByRole('button', { name: 'Network: default' }))
    expect(await screen.findByText('Disconnect to switch networks.')).toBeTruthy()
    const home = screen.getByRole('menuitem', { name: /^home/ })
    expect(home.getAttribute('aria-disabled') ?? home.getAttribute('data-disabled')).not.toBeNull()
    await user.click(home)
    expect(callsOf(api, 'use')).toEqual([])
  })

  it('opens Join from the picker and comes back', async () => {
    const { user } = renderApp()
    await user.click(await screen.findByRole('button', { name: 'Network: default' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Join a network' }))
    expect(await screen.findByRole('heading', { name: 'Join a network' })).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Back' }))
    expect(await screen.findByRole('button', { name: 'Network: default' })).toBeTruthy()
  })
})
