// Settings of the network shown: the on-demand idle time and names (which
// apply at the next Connect), the app's version and update check, its log,
// and leaving the network.
import { Stack } from '@chakra-ui/react'
import { FormAlert, SettingsPage } from '@wargasipil/san-ui-kit'
import { useText } from '../../i18n/useText'
import { isUpHere } from '../../vpn/state'
import { useVpn } from '../../vpn/VpnProvider'
import { AppCard } from './parts/AppCard'
import { ConnectionCard } from './parts/ConnectionCard'
import { LeaveCard } from './parts/LeaveCard'
import { useConnectionSettings } from './useConnectionSettings'

export function SettingsScreen() {
  const { t } = useText()
  const { status, selected } = useVpn()
  const network = selected!
  const form = useConnectionSettings(network)
  const upHere = isUpHere(status) && status?.profile === network.profile

  return (
    <Stack gap="4">
      {upHere && (
        <FormAlert status="info" focusOnShow={false} data-testid="next-connect">
          {t('settings.nextConnect')}
        </FormAlert>
      )}
      <ConnectionCard network={network} values={form.values} idleError={form.idleError} onIdle={form.setIdle} onNames={form.setNames} />
      <AppCard />
      <LeaveCard network={network} upHere={upHere} />
      <SettingsPage.UnsavedBar count={form.changes} onDiscard={form.discard} onSave={form.save} />
    </Stack>
  )
}
