// The bottom bar of the three screens, as on Android: an icon in a pill over
// its name, the selected one in the brand colour. data-san-bottom-bar lifts
// the kit's toasts above it.
import { Box, Tabs } from '@chakra-ui/react'
import { icons, SanIcon, type LucideIcon } from '@wargasipil/san-ui-kit'
import { PowerIcon } from 'lucide-react'
import type { AppKey } from '../i18n/messages'
import { useText } from '../i18n/useText'

export type TabValue = 'connect' | 'members' | 'settings'

const tabs: { value: TabValue; label: AppKey; icon: LucideIcon }[] = [
  { value: 'connect', label: 'tab.connect', icon: PowerIcon },
  { value: 'members', label: 'tab.members', icon: icons.users },
  { value: 'settings', label: 'tab.settings', icon: icons.settings },
]

// tabBarHeight is the bar's height, which the kit's save bar sits above.
export const tabBarHeight = '4rem'

export function TabBar() {
  const { t } = useText()
  return (
    <Tabs.List
      aria-label={t('tab.label')}
      data-san-bottom-bar=""
      flexShrink={0}
      display="grid"
      gridTemplateColumns="repeat(3, 1fr)"
      h={tabBarHeight}
      bg="surface"
      borderTopWidth="1px"
      borderColor="border"
    >
      {tabs.map((tab) => (
        <Tabs.Trigger
          key={tab.value}
          value={tab.value}
          h="full"
          display="flex"
          flexDirection="column"
          alignItems="center"
          justifyContent="center"
          gap="0.5"
          textStyle="xs"
          color="ink.muted"
          rounded="none"
          _selected={{ color: 'brand.fg', fontWeight: 'semibold' }}
          css={{ '&[data-selected] [data-pill]': { bg: 'brand.subtle' } }}
        >
          <Box data-pill="" px="5" py="1" rounded="full">
            <SanIcon icon={tab.icon} size="md" />
          </Box>
          {t(tab.label)}
        </Tabs.Trigger>
      ))}
    </Tabs.List>
  )
}
