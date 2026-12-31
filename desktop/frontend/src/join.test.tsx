// Join: the first network, the checks before the Go side is asked, and the
// Go side's refusal shown on the form.
import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { sampleInvite } from './api/fakeData'
import { callsOf, renderApp } from './test/render'

describe('join', () => {
  it('joins the first network and opens Connect', async () => {
    const { api, user } = renderApp({ scenario: 'empty' })
    await user.type(await screen.findByRole('textbox', { name: 'Invite' }), sampleInvite)
    expect((screen.getByRole('textbox', { name: 'Profile name' }) as HTMLInputElement).value).toBe('default')
    await user.click(screen.getByRole('button', { name: 'Join' }))

    expect(await screen.findByRole('button', { name: 'Network: default' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Connect' })).toBeTruthy()
    expect(callsOf(api, 'join')).toEqual([[sampleInvite, 'default']])
  })

  it('shows the error the Go side answers, and stays on Join', async () => {
    const { api, user } = renderApp({ scenario: 'empty' })
    api.failNext.join = 'join: the relay refused: invite already used'
    await user.type(await screen.findByRole('textbox', { name: 'Invite' }), sampleInvite)
    await user.click(screen.getByRole('button', { name: 'Join' }))

    const alert = await screen.findByTestId('join-refused')
    expect(alert.textContent).toContain('join: the relay refused: invite already used')
    expect(screen.getByRole('heading', { name: 'Join a network' })).toBeTruthy()
  })

  it('checks the invite and the profile name before asking', async () => {
    const { api, user } = renderApp()
    await user.click(await screen.findByRole('button', { name: 'Network: default' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Join a network' }))
    const invite = await screen.findByRole('textbox', { name: 'Invite' })

    await user.type(invite, 'hello')
    await user.click(screen.getByRole('button', { name: 'Join' }))
    expect(await screen.findByText('An invite starts with sanvpn1_')).toBeTruthy()

    await user.clear(invite)
    await user.type(invite, sampleInvite)
    await user.click(screen.getByRole('button', { name: 'Join' }))
    expect(await screen.findByText('Name the profile: this machine has a network already.')).toBeTruthy()

    await user.type(screen.getByRole('textbox', { name: 'Profile name' }), 'home')
    await user.click(screen.getByRole('button', { name: 'Join' }))
    expect(await screen.findByText('This machine has a network called home already.')).toBeTruthy()
    expect(callsOf(api, 'join')).toEqual([])
  })

  it('joins a second network under its own profile and switches to it', async () => {
    const { api, user } = renderApp()
    await user.click(await screen.findByRole('button', { name: 'Network: default' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Join a network' }))
    await user.click(await screen.findByRole('button', { name: 'Paste' }))
    await user.type(screen.getByRole('textbox', { name: 'Profile name' }), 'lab')
    await user.click(screen.getByRole('button', { name: 'Join' }))

    expect(await screen.findByRole('button', { name: 'Network: lab' })).toBeTruthy()
    expect(callsOf(api, 'join')).toEqual([[sampleInvite, 'lab']])
    expect(callsOf(api, 'use')).toEqual([['lab']])
  })
})
