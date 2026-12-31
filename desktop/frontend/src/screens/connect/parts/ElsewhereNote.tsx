// Shown when another process runs a network: `san_vpn up` (with its pid) or
// the boot service (with its name). The app offers no Connect then.
import { FormAlert, CodeBlock } from '@wargasipil/san-ui-kit'
import { Stack } from '@chakra-ui/react'
import type { Status } from '../../../api/types'
import { useText } from '../../../i18n/useText'

export function ElsewhereNote({ status }: { status: Status }) {
  const { t } = useText()
  const service = status.service
  const profileArg = status.profile === 'default' ? '' : ` --profile ${status.profile}`
  return (
    <Stack gap="2">
      <FormAlert status="info" title={t('elsewhere.title')} focusOnShow={false} data-testid="elsewhere">
        {service
          ? t('elsewhere.service', { service, profile: status.profile })
          : t('elsewhere.up', { profile: status.profile, pid: status.pid ?? 0 })}
      </FormAlert>
      {service && <CodeBlock code={`san_vpn service stop${profileArg}`} title={t('elsewhere.stop')} size="sm" />}
    </Stack>
  )
}
