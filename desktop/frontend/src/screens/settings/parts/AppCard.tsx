// The app itself: its version and the update check (which only shows the
// release page: the app never replaces itself), and its recent log.
import { Button } from '@chakra-ui/react'
import { BusyButton, CodeBlock, icons, notify, SettingsPage } from '@wargasipil/san-ui-kit'
import { useState } from 'react'
import { useApi } from '../../../api/context'
import type { Update } from '../../../api/types'
import { useText } from '../../../i18n/useText'
import { useVpn } from '../../../vpn/VpnProvider'

export function AppCard() {
  const api = useApi()
  const { t } = useText()
  const { info } = useVpn()
  const [update, setUpdate] = useState<Update | null>(null)
  const [logs, setLogs] = useState<string[] | null>(null)

  const check = async () => {
    try {
      setUpdate(await api.checkUpdate())
    } catch (error) {
      notify.failed({ title: t('settings.checkFailed'), error })
    }
  }
  const toggleLog = async () => {
    if (logs) return setLogs(null)
    try {
      setLogs(await api.logs())
    } catch (error) {
      notify.failed({ title: t('settings.logFailed'), error })
    }
  }

  const result = !update
    ? t('settings.versionHelp')
    : update.newer
      ? t('settings.newer', { latest: update.latest })
      : update.local
        ? t('settings.local', { latest: update.latest })
        : t('settings.upToDate', { latest: update.latest })

  return (
    <SettingsPage.Card title={t('settings.app')}>
      <SettingsPage.Row label={t('settings.version', { version: info?.version ?? '…' })} help={result}>
        {update ? (
          <Button variant="outline" size="sm" onClick={() => void api.openUrl(update.url)}>
            <icons.openExternal />
            {t('settings.openRelease')}
          </Button>
        ) : (
          <BusyButton variant="outline" size="sm" busyLabel={t('settings.checking')} onClick={check}>
            <icons.refresh />
            {t('settings.check')}
          </BusyButton>
        )}
      </SettingsPage.Row>
      <SettingsPage.Row label={t('settings.log')} help={t('settings.logHelp')}>
        <BusyButton variant="outline" size="sm" onClick={toggleLog}>
          <icons.file />
          {logs ? t('settings.hideLog') : t('settings.showLog')}
        </BusyButton>
      </SettingsPage.Row>
      {logs && <CodeBlock mb="3" code={logs.length > 0 ? logs.join('\n') : t('settings.logEmpty')} language="log" size="sm" maxH="15rem" wrap />}
    </SettingsPage.Card>
  )
}
