// Settings: the idle time's rule, names, the next-Connect note, the update
// check, and leaving only after a confirmation.
import { screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { callsOf, renderApp } from './test/render'

async function openSettings(user: ReturnType<typeof renderApp>['user']) {
  await user.click(await screen.findByRole('tab', { name: 'Settings' }))
  return screen.findByRole('textbox', { name: 'On-demand idle time' })
}

describe('settings', () => {
  it('refuses an idle time under 30 s and sends nothing', async () => {
    const { api, user } = renderApp()
    const idle = await openSettings(user)
    await user.clear(idle)
    await user.type(idle, '10')
    await user.click(await screen.findByRole('button', { name: /Save/ }))

    expect(await screen.findByText('At least 30 seconds, or 0 to stay connected.')).toBeTruthy()
    expect(idle.getAttribute('aria-invalid')).toBe('true')
    expect(callsOf(api, 'setIdle')).toEqual([])
  })

  it('takes 0 (stay connected) and 30 s', async () => {
    const { api, user } = renderApp()
    await user.click(await screen.findByRole('button', { name: 'Network: default' }))
    await user.click(await screen.findByRole('menuitem', { name: /^home/ }))
    await screen.findByRole('button', { name: 'Network: home' })
    const idle = await openSettings(user)
    expect((idle as HTMLInputElement).value).toBe('300')

    await user.clear(idle)
    await user.type(idle, '0')
    await user.click(await screen.findByRole('button', { name: /Save/ }))
    expect(await screen.findByText('Settings saved')).toBeTruthy()
    expect(callsOf(api, 'setIdle')).toEqual([['home', 0]])

    await user.clear(idle)
    await user.type(idle, '30')
    await user.click(await screen.findByRole('button', { name: /Save/ }))
    await waitFor(() => expect(callsOf(api, 'setIdle')).toEqual([['home', 0], ['home', 30]]))
  })

  it('turns names off', async () => {
    const { api, user } = renderApp()
    await openSettings(user)
    await user.click(screen.getByRole('checkbox', { name: 'Names (DNS)' }))
    await user.click(await screen.findByRole('button', { name: /Save/ }))
    await screen.findByText('Settings saved')
    expect(callsOf(api, 'setNames')).toEqual([['default', false]])
  })

  it('says changes apply at the next Connect while connected', async () => {
    const { user } = renderApp({ scenario: 'connected' })
    await openSettings(user)
    expect(screen.getByTestId('next-connect').textContent).toContain('Changes apply at the next Connect.')
  })

  it('checks for an update and offers the release page', async () => {
    const { api, user } = renderApp()
    await openSettings(user)
    await user.click(screen.getByRole('button', { name: 'Check for update' }))
    expect(await screen.findByText('Update available: v0.9.1.')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Open release page' }))
    expect(callsOf(api, 'openUrl')).toEqual([['https://github.com/wargasipil/san_vpn/releases/tag/v0.9.1']])
  })

  it('asks before leaving, and leaves only on Leave', async () => {
    const { api, user } = renderApp()
    await openSettings(user)
    await user.click(screen.getByRole('button', { name: 'Leave default' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Leave default?')).toBeTruthy()
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(callsOf(api, 'leave')).toEqual([])

    await user.click(screen.getByRole('button', { name: 'Leave default' }))
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Leave' }))
    expect(await screen.findByText('Left default')).toBeTruthy()
    expect(callsOf(api, 'leave')).toEqual([['default']])
    // home is left, and becomes the network shown.
    expect(await screen.findByRole('button', { name: 'Network: home' })).toBeTruthy()
  })
})
