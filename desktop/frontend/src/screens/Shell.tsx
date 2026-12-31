// The screens of a machine that has joined a network: the header with the
// network picker, Connect, Members and Settings, and the bottom tabs.
import { Tabs } from '@chakra-ui/react'
import { useState } from 'react'
import { AppHeader } from '../parts/AppHeader'
import { frameProps, Page } from '../parts/Frame'
import { NetworkPicker } from '../parts/NetworkPicker'
import { TabBar, tabBarHeight, type TabValue } from '../parts/TabBar'
import { ConnectScreen } from './connect/ConnectScreen'
import { MembersScreen } from './members/MembersScreen'
import { SettingsScreen } from './settings/SettingsScreen'

export function Shell({ onJoin }: { onJoin(): void }) {
  const [tab, setTab] = useState<TabValue>('connect')
  return (
    <Tabs.Root
      value={tab}
      onValueChange={({ value }) => setTab(value as TabValue)}
      variant="plain"
      lazyMount
      unmountOnExit
      {...frameProps}
      gap="0"
      css={{ '--san-bottom-bar-height': tabBarHeight }}
    >
      <AppHeader>
        <NetworkPicker onJoin={onJoin} />
      </AppHeader>
      <Tabs.Content value="connect" asChild>
        <Page>
          <ConnectScreen />
        </Page>
      </Tabs.Content>
      <Tabs.Content value="members" asChild>
        <Page>
          <MembersScreen onOpenConnect={() => setTab('connect')} />
        </Page>
      </Tabs.Content>
      <Tabs.Content value="settings" asChild>
        <Page>
          <SettingsScreen />
        </Page>
      </Tabs.Content>
      <TabBar />
    </Tabs.Root>
  )
}
