// One member: its device icon, name, address and name in the network, and
// whether it is online, asleep or offline. A click on another member picks
// it for the ssh line.
import { Box, chakra, Text } from '@chakra-ui/react'
import { SanIcon, StatusBadge } from '@wargasipil/san-ui-kit'
import type { Member } from '../../../api/types'
import { lastSeen } from '../../../format'
import { useText } from '../../../i18n/useText'
import { deviceIcon } from '../deviceIcon'

export interface MemberRowProps {
  m: Member
  picked: boolean
  now: Date
  onPick?(): void
}

export function MemberRow({ m, picked, now, onPick }: MemberRowProps) {
  const { t } = useText()
  const seen = lastSeen(m.lastHandshake, now)
  const detail = m.self || m.online ? '' : m.asleep ? t('members.asleepHelp') : t(seen.key, seen.n === undefined ? undefined : { n: seen.n })
  const badge = m.online ? (
    <StatusBadge status="passed" size="sm" label={t('members.online')} />
  ) : m.asleep ? (
    <StatusBadge status="info" size="sm" label={t('members.asleep')} />
  ) : (
    <StatusBadge status="pending" size="sm" label={t('members.offline')} />
  )
  const body = (
    <>
      <SanIcon icon={deviceIcon(m.name)} size="md" color="brand.fg" />
      <Box flex="1" minW="0">
        <Text fontWeight="semibold" truncate>
          {m.name}
          {m.self && (
            <Text as="span" fontWeight="normal" color="ink.muted">
              {' '}
              ({t('members.you')})
            </Text>
          )}
        </Text>
        <Text textStyle="xs" color="ink.muted" truncate>
          {[m.ip, m.fqdn, detail].filter(Boolean).join(' · ')}
        </Text>
      </Box>
      {badge}
    </>
  )
  const rowProps = { display: 'flex', alignItems: 'center', gap: '3', w: 'full', px: '4', py: '3', textAlign: 'start' } as const
  return (
    <Box as="li" listStyleType="none" _notFirst={{ borderTopWidth: '1px', borderColor: 'border' }}>
      {onPick ? (
        <chakra.button
          type="button"
          {...rowProps}
          aria-pressed={picked}
          cursor="pointer"
          onClick={onPick}
          _hover={{ bg: 'bg.muted' }}
          _pressed={{ bg: 'brand.subtle' }}
          _focusVisible={{ outline: '2px solid', outlineColor: 'brand.focusRing', outlineOffset: '-2px' }}
        >
          {body}
        </chakra.button>
      ) : (
        <Box {...rowProps}>{body}</Box>
      )}
    </Box>
  )
}
