// Leaving the network, in the danger card. It always asks first; the Go side
// takes the network down first when this app runs it, and refuses while
// `san_vpn up` or the service runs it (the dialog then shows its error).
import { Button } from '@chakra-ui/react'
import { confirm, icons, notify, SettingsPage } from '@wargasipil/san-ui-kit'
import { useApi } from '../../../api/context'
import type { Network } from '../../../api/types'
import { useText } from '../../../i18n/useText'
import { useVpn } from '../../../vpn/VpnProvider'

export function LeaveCard({ network, upHere }: { network: Network; upHere: boolean }) {
  const api = useApi()
  const { t } = useText()
  const { reload } = useVpn()
  const profile = network.profile

  const leave = async () => {
    const text = t('leave.confirmText')
    const left = await confirm({
      title: t('leave.confirmTitle', { profile }),
      description: upHere ? `${text} ${t('leave.confirmUp')}` : text,
      destructive: true,
      confirmLabel: t('leave.confirm'),
      translations: { failed: t('leave.failed') },
      onConfirm: () => api.leave(profile),
    })
    if (!left) return
    await reload().catch(() => {})
    notify(t('leave.done', { profile }), 'success')
  }

  return (
    <SettingsPage.Card tone="danger" title={t('leave.title')} description={t('leave.help', { profile })}>
      <Button variant="outline" colorPalette="red" alignSelf="start" my="3" onClick={() => void leave()}>
        <icons.signOut />
        {t('leave.button', { profile })}
      </Button>
    </SettingsPage.Card>
  )
}
