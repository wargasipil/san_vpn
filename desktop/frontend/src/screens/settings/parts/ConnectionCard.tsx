// The network's connection settings: the on-demand idle time and the
// members' names.
import { Input, Switch } from '@chakra-ui/react'
import { SettingsPage } from '@wargasipil/san-ui-kit'
import { useId } from 'react'
import type { Network } from '../../../api/types'
import { useText } from '../../../i18n/useText'
import type { ConnectionValues } from '../useConnectionSettings'

export interface ConnectionCardProps {
  network: Network
  values: ConnectionValues
  idleError: string
  onIdle(idle: string): void
  onNames(names: boolean): void
}

export function ConnectionCard({ network, values, idleError, onIdle, onNames }: ConnectionCardProps) {
  const { t } = useText()
  const idleId = useId()
  const namesId = useId()
  return (
    <SettingsPage.Card title={t('settings.connection')} description={t('settings.connectionHelp', { profile: network.profile })}>
      <SettingsPage.Row label={t('settings.idle')} help={t('settings.idleHelp')} htmlFor={idleId} error={idleError || undefined}>
        <Input
          id={idleId}
          inputMode="numeric"
          maxW="32"
          bg="surface"
          value={values.idle}
          aria-invalid={idleError ? true : undefined}
          onChange={(e) => onIdle(e.target.value)}
        />
      </SettingsPage.Row>
      <SettingsPage.Row
        label={t('settings.names')}
        help={t('settings.namesHelp', { example: `office.${network.domain}` })}
        labelId={namesId}
        inline
      >
        <Switch.Root colorPalette="brand" checked={values.names} onCheckedChange={({ checked }) => onNames(checked)} ids={{ label: namesId }}>
          <Switch.HiddenInput />
          <Switch.Control />
        </Switch.Root>
      </SettingsPage.Row>
    </SettingsPage.Card>
  )
}
