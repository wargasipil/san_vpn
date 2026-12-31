// Members: who is on the network that is up, online or asleep, with their
// addresses, and an ssh line for the one picked. The list comes from the
// relay, so it is empty while the network is down.
import { Box, Button, Flex, Heading, Stack, Text } from '@chakra-ui/react'
import { EmptyState, SanIcon } from '@wargasipil/san-ui-kit'
import { PowerIcon } from 'lucide-react'
import { useState } from 'react'
import { useText } from '../../i18n/useText'
import { relayLabel } from '../../format'
import { statusOf } from '../../vpn/state'
import { useVpn } from '../../vpn/VpnProvider'
import { MemberRow } from './parts/MemberRow'
import { SshLine } from './parts/SshLine'
import { useSshUser } from './useSshUser'

export function MembersScreen({ onOpenConnect }: { onOpenConnect(): void }) {
  const { t } = useText()
  const { status, selected } = useVpn()
  const [user, setUser] = useSshUser()
  const [picked, setPicked] = useState<string | null>(null)
  const network = selected!
  const mine = statusOf(status, network)
  const members = mine?.members ?? []

  if (!mine || mine.state === 'stopped' || members.length === 0) {
    const waiting = !!mine && mine.state !== 'stopped'
    return (
      <EmptyState.Root size="md">
        <EmptyState.Indicator>
          <SanIcon name="users" size="lg" />
        </EmptyState.Indicator>
        <EmptyState.Title>{waiting ? t('members.waiting') : t('members.empty')}</EmptyState.Title>
        {!waiting && (
          <>
            <EmptyState.Description>{t('members.emptyText')}</EmptyState.Description>
            <EmptyState.Actions>
              <Button variant="outline" onClick={onOpenConnect}>
                <PowerIcon />
                {t('members.openConnect')}
              </Button>
            </EmptyState.Actions>
          </>
        )}
      </EmptyState.Root>
    )
  }

  const others = members.filter((m) => !m.self)
  const target = others.find((m) => m.name === picked) ?? others.find((m) => m.online) ?? others[0]
  // With names off the members' names do not resolve here: use addresses.
  const address = (name: string, fqdn: string, ip: string) => (network.names ? fqdn || name : ip)
  const now = new Date()

  return (
    <Stack gap="5">
      <Flex align="baseline" justify="space-between" gap="3">
        <Heading as="h2" textStyle="lg" fontWeight="bold">
          {t('members.title')}
        </Heading>
        <Text textStyle="sm" color="ink.muted">
          {t('members.count', { online: mine.online, total: others.length })}
        </Text>
      </Flex>
      <Box
        as="ul"
        aria-label={t('members.list', { network: relayLabel(network.relay) })}
        m="0"
        p="0"
        bg="surface"
        borderWidth="1px"
        borderColor="border"
        rounded="lg"
        overflow="hidden"
      >
        {members.map((m) => (
          <MemberRow key={m.name} m={m} now={now} picked={!m.self && m.name === target?.name} onPick={m.self ? undefined : () => setPicked(m.name)} />
        ))}
      </Box>
      {target && <SshLine address={address(target.name, target.fqdn, target.ip)} user={user} onUserChange={setUser} />}
    </Stack>
  )
}
