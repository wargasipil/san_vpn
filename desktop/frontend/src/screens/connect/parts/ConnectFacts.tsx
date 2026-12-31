// The numbers and facts under the power button: the relay's round trip and
// the members online as tiles, then this machine, the relay, the traffic and
// the addresses that go through the VPN.
import { HStack, SimpleGrid, Text } from '@chakra-ui/react'
import { FactList, SanIcon, Stat } from '@wargasipil/san-ui-kit'
import { ArrowDownIcon, ArrowUpIcon } from 'lucide-react'
import type { Network, Status } from '../../../api/types'
import { formatBytes, hostAddress, relayLabel } from '../../../format'
import { useText } from '../../../i18n/useText'

export interface ConnectFactsProps {
  network: Network
  // status is the network's status, null while another one is up.
  status: Status | null
  // pingMs is the relay round trip: undefined while measuring, null when the
  // relay did not answer.
  pingMs: number | null | undefined
}

export function ConnectFacts({ network, status, pingMs }: ConnectFactsProps) {
  const { t, lang } = useText()
  const others = (status?.members ?? []).filter((m) => !m.self)
  return (
    <>
      <SimpleGrid columns={2} gap="3">
        <Stat
          size="sm"
          p="3"
          label={t('connect.roundTrip')}
          value={pingMs === null ? t('connect.unreachable') : pingMs}
          unit={typeof pingMs === 'number' ? 'ms' : undefined}
          loading={pingMs === undefined}
        />
        <Stat
          size="sm"
          p="3"
          label={t('connect.membersOnline')}
          value={others.length > 0 ? status?.online : '–'}
          unit={others.length > 0 ? t('connect.of', { n: others.length }) : undefined}
        />
      </SimpleGrid>
      <FactList
        mt="3"
        items={[
          { id: 'self', label: t('connect.thisMachine'), value: `${network.name}.${network.domain} · ${hostAddress(network.address)}` },
          { id: 'relay', label: t('connect.relay'), value: relayLabel(network.relay) },
          {
            id: 'traffic',
            label: t('connect.traffic'),
            value: (
              <HStack gap="3" justify="end">
                <HStack gap="1">
                  <SanIcon icon={ArrowUpIcon} size="sm" color="brand.fg" label={t('connect.sent')} />
                  <Text as="span">{formatBytes(status?.txBytes ?? 0, lang)}</Text>
                </HStack>
                <HStack gap="1">
                  <SanIcon icon={ArrowDownIcon} size="sm" color="brand.fg" label={t('connect.received')} />
                  <Text as="span">{formatBytes(status?.rxBytes ?? 0, lang)}</Text>
                </HStack>
              </HStack>
            ),
          },
          { id: 'network', label: t('connect.onlyVpn'), value: network.network },
        ]}
      />
    </>
  )
}
