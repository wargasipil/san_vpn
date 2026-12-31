// The header's network picker: this machine's networks (the CLI's profiles),
// switching the current one, and joining another. Switching waits while this
// app has a network up: the screens follow the network that is up.
import { Box, chakra, Menu, Portal, Text } from '@chakra-ui/react'
import { icons, notify, SanIcon, StatusBadge } from '@wargasipil/san-ui-kit'
import { CheckIcon } from 'lucide-react'
import { useApi } from '../api/context'
import { hostAddress, relayLabel } from '../format'
import { useText } from '../i18n/useText'
import { isUpHere } from '../vpn/state'
import { useVpn } from '../vpn/VpnProvider'

// joinValue is the menu value of "Join a network"; no profile can be named
// so (profiles have no underscores).
const joinValue = '_join'

export function NetworkPicker({ onJoin }: { onJoin(): void }) {
  const api = useApi()
  const { t } = useText()
  const { networks, selected, status, reload } = useVpn()
  if (!networks || !selected) return null
  const locked = isUpHere(status)

  const choose = async (profile: string) => {
    if (profile === selected.profile) return
    try {
      await api.use(profile)
      await reload()
      notify(t('picker.switched', { profile }), 'success')
    } catch (error) {
      notify.failed({ title: t('picker.switchFailed'), error })
    }
  }

  return (
    <Menu.Root positioning={{ placement: 'bottom-start' }} onSelect={({ value }) => (value === joinValue ? onJoin() : void choose(value))}>
      <Menu.Trigger asChild>
        <chakra.button
          type="button"
          aria-label={`${t('picker.label')}: ${selected.profile}`}
          display="flex"
          alignItems="center"
          gap="1.5"
          minW="0"
          maxW="full"
          ms="-2"
          px="2"
          py="1"
          rounded="md"
          textAlign="start"
          cursor="pointer"
          _hover={{ bg: 'bg.muted' }}
          _focusVisible={{ outline: '2px solid', outlineColor: 'brand.focusRing' }}
        >
          <Box minW="0">
            <Text textStyle="md" fontWeight="bold" lineHeight="short" truncate>
              {selected.profile}
            </Text>
            <Text textStyle="xs" color="ink.muted" truncate>
              {relayLabel(selected.relay)} · {hostAddress(selected.address)}
            </Text>
          </Box>
          <SanIcon name="expand" size="sm" color="brand.fg" />
        </chakra.button>
      </Menu.Trigger>
      <Portal>
        <Menu.Positioner>
          <Menu.Content minW="72" maxW="calc(100vw - 2rem)">
            <Menu.ItemGroup>
              <Menu.ItemGroupLabel>{t('picker.choose')}</Menu.ItemGroupLabel>
              {locked && (
                <Text px="2" pb="1.5" textStyle="xs" color="ink.muted">
                  {t('picker.locked')}
                </Text>
              )}
              {networks.map((n) => (
                <Menu.Item key={n.profile} value={n.profile} disabled={locked && !n.here} aria-current={n.profile === selected.profile || undefined}>
                  <Box flex="1" minW="0">
                    <Text fontWeight="semibold" truncate>
                      {n.profile}
                    </Text>
                    <Text textStyle="xs" color="ink.muted" truncate>
                      {n.name} · {hostAddress(n.address)} · {relayLabel(n.relay)}
                    </Text>
                  </Box>
                  {n.running && <StatusBadge status="running" size="sm" label={n.here ? t('picker.upHere') : t('picker.upElsewhere')} />}
                  {n.profile === selected.profile && <SanIcon icon={CheckIcon} size="sm" color="brand.fg" />}
                </Menu.Item>
              ))}
            </Menu.ItemGroup>
            <Menu.Separator />
            <Menu.Item value={joinValue}>
              <icons.add />
              {t('picker.join')}
            </Menu.Item>
          </Menu.Content>
        </Menu.Positioner>
      </Portal>
    </Menu.Root>
  )
}
