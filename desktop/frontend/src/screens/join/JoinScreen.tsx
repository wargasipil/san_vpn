// Join: paste an invite (there is no camera here), name the profile, join.
// The first network is the only screen until this machine has joined one;
// later ones open from the network picker, with a back button.
import { Button, Field, Heading, IconButton, Input, Stack, Text, Textarea } from '@chakra-ui/react'
import { BusyButton, FormAlert, icons, notify, SanForm } from '@wargasipil/san-ui-kit'
import { ClipboardPasteIcon } from 'lucide-react'
import { useState } from 'react'
import { useApi } from '../../api/context'
import { errorText } from '../../api/types'
import { hostAddress } from '../../format'
import { useText } from '../../i18n/useText'
import { AppHeader } from '../../parts/AppHeader'
import { Frame, Page } from '../../parts/Frame'
import { isUpHere } from '../../vpn/state'
import { useVpn } from '../../vpn/VpnProvider'
import { checkJoin, invitePrefix, type JoinProblem } from './validate'

export function JoinScreen({ onBack }: { onBack?(): void }) {
  const api = useApi()
  const { t } = useText()
  const { networks, status, reload } = useVpn()
  const taken = (networks ?? []).map((n) => n.profile)
  const [invite, setInvite] = useState('')
  const [profile, setProfile] = useState(taken.length === 0 ? 'default' : '')
  const [problem, setProblem] = useState<JoinProblem | null>(null)
  // refused is the Go side's answer when it would not join.
  const [refused, setRefused] = useState('')

  const submit = async () => {
    const p = checkJoin(invite, profile, taken)
    setProblem(p)
    setRefused('')
    if (p) return
    try {
      const n = await api.join(invite.trim(), profile.trim())
      // Show the new network, unless one is up here: the screens follow it.
      if (!n.current && !isUpHere(status)) await api.use(n.profile).catch(() => {})
      await reload()
      notify(t('join.done', { name: n.name, address: hostAddress(n.address) }), 'success')
      onBack?.()
    } catch (error) {
      setRefused(errorText(error))
    }
  }

  const paste = async () => {
    try {
      const text = (await api.readClipboard()).trim()
      if (text) setInvite(text)
    } catch (error) {
      notify.failed({ title: t('join.pasteFailed'), error })
    }
  }

  const error = (field: JoinProblem['field']) => (problem?.field === field ? t(problem.key, problem.vars) : '')

  return (
    <Frame>
      <AppHeader
        start={
          onBack && (
            <IconButton aria-label={t('join.back')} variant="ghost" size="sm" onClick={onBack}>
              <icons.back />
            </IconButton>
          )
        }
      >
        <Heading as="h1" textStyle="lg" fontWeight="bold" truncate>
          {t('join.title')}
        </Heading>
      </AppHeader>
      <Page>
        <SanForm onSubmit={submit} failedTitle={t('join.failed')}>
          <Stack gap="4">
            <Text textStyle="sm" color="ink.muted">
              {t('join.intro')}
            </Text>
            {refused && (
              <FormAlert status="error" title={t('join.failed')} data-testid="join-refused">
                {refused}
              </FormAlert>
            )}
            <Field.Root invalid={!!error('invite')}>
              <Field.Label>{t('join.invite')}</Field.Label>
              <Textarea
                name="invite"
                rows={4}
                bg="surface"
                fontFamily="mono"
                textStyle="sm"
                spellCheck={false}
                autoComplete="off"
                placeholder={`${invitePrefix}…`}
                value={invite}
                onChange={(e) => setInvite(e.target.value)}
              />
              <Field.ErrorText>{error('invite')}</Field.ErrorText>
            </Field.Root>
            <Button variant="outline" size="sm" alignSelf="start" onClick={() => void paste()}>
              <ClipboardPasteIcon />
              {t('join.paste')}
            </Button>
            <Field.Root invalid={!!error('profile')}>
              <Field.Label>{t('join.profile')}</Field.Label>
              <Input
                name="profile"
                bg="surface"
                spellCheck={false}
                autoComplete="off"
                placeholder={t('join.profilePlaceholder')}
                value={profile}
                onChange={(e) => setProfile(e.target.value)}
              />
              {error('profile') ? <Field.ErrorText>{error('profile')}</Field.ErrorText> : <Field.HelperText>{t('join.profileHelp')}</Field.HelperText>}
            </Field.Root>
            <BusyButton type="submit" colorPalette="brand" size="lg" w="full" busyLabel={t('join.joining')}>
              <icons.signIn />
              {t('join.submit')}
            </BusyButton>
            <Text textAlign="center" textStyle="xs" color="ink.muted">
              {t('join.footer')}
            </Text>
          </Stack>
        </SanForm>
      </Page>
    </Frame>
  )
}
