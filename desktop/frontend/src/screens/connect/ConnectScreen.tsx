// Connect: the power button, the state, this machine's address and the
// relay's round trip, as on Android. While another process runs a network
// (`san_vpn up`, the service) it says which, and offers no Connect.
import { Box, Heading, Text } from '@chakra-ui/react'
import { FormAlert, notify, useBusyAction } from '@wargasipil/san-ui-kit'
import { useApi } from '../../api/context'
import { relayLabel } from '../../format'
import type { AppKey } from '../../i18n/messages'
import { useText } from '../../i18n/useText'
import { isElsewhere, isUpHere, isWorking, statusOf } from '../../vpn/state'
import { useVpn } from '../../vpn/VpnProvider'
import { ConnectFacts } from './parts/ConnectFacts'
import { ElsewhereNote } from './parts/ElsewhereNote'
import { PowerButton } from './parts/PowerButton'
import { useRelayPing } from './useRelayPing'

const stateKeys: Record<string, AppKey> = {
  stopped: 'state.stopped',
  starting: 'state.starting',
  connecting: 'state.connecting',
  connected: 'state.connected',
  asleep: 'state.asleep',
  disconnected: 'state.disconnected',
  stopping: 'state.stopping',
  elsewhere: 'state.elsewhere',
}

export function ConnectScreen() {
  const api = useApi()
  const { t } = useText()
  const { info, status, selected, reload } = useVpn()
  const state = status?.state ?? 'stopped'
  const network = selected!
  const ping = useRelayPing(network.profile, state)
  const upHere = isUpHere(status)
  const elsewhere = isElsewhere(status)
  const notAdmin = info !== null && !info.elevated

  const toggle = useBusyAction(async () => {
    try {
      if (upHere) await api.disconnect()
      else await api.connect(network.profile)
    } catch (error) {
      notify.failed({ title: t(upHere ? 'connect.disconnectFailed' : 'connect.failed'), error })
    }
    await reload().catch(() => {})
  })

  const mine = statusOf(status, network)
  const others = (mine?.members ?? []).filter((m) => !m.self)
  const relay = relayLabel(network.relay)
  const subtitle =
    upHere && others.length > 0
      ? t('connect.online', { network: relay, online: mine?.online ?? 0, total: others.length })
      : upHere || elsewhere || notAdmin
        ? relay
        : t('connect.clickToConnect', { network: relay })
  const error = status?.error && state !== 'connected' && !elsewhere ? status.error : ''

  return (
    <Box>
      {notAdmin && !upHere && (
        <FormAlert status="warning" focusOnShow={false} mb="4">
          {t('connect.notAdmin')}
        </FormAlert>
      )}
      <Box pt="2">
        <PowerButton
          on={upHere}
          working={isWorking(status)}
          disabled={status === null || elsewhere || state === 'stopping' || (notAdmin && !upHere)}
          busy={toggle.busy}
          label={elsewhere ? t('state.elsewhere') : upHere ? t('connect.disconnect') : t('connect.connect')}
          onClick={() => void toggle.run()}
        />
      </Box>
      <Heading as="h2" mt="4" textAlign="center" textStyle="xl" fontWeight="bold" data-testid="state">
        {t(stateKeys[state] ?? 'state.stopped')}
      </Heading>
      <Text mt="1" textAlign="center" textStyle="sm" color="ink.muted">
        {subtitle}
      </Text>
      {error && (
        <Text mt="2" textAlign="center" textStyle="sm" color="fg.error" role="alert">
          {error}
        </Text>
      )}
      {elsewhere && status && (
        <Box mt="5">
          <ElsewhereNote status={status} />
        </Box>
      )}
      <Box mt="5">
        <ConnectFacts network={network} status={mine} pingMs={ping} />
      </Box>
    </Box>
  )
}
