// The app: the kit's provider (light and dark, English and Indonesian, the
// toasts and the confirm dialog), the VpnApi, and the screen to show. Until
// this machine joins a network that is Join alone, as on Android; then the
// three screens, with Join again from the network picker.
import { SanProvider } from '@wargasipil/san-ui-kit'
import { useState } from 'react'
import { ApiProvider } from './api/context'
import type { VpnApi } from './api/types'
import { messages } from './i18n/messages'
import { LoadingView } from './parts/LoadingView'
import { JoinScreen } from './screens/join/JoinScreen'
import { Shell } from './screens/Shell'
import { VpnProvider, useVpn } from './vpn/VpnProvider'

export default function App({ api }: { api: VpnApi }) {
  return (
    <SanProvider messages={messages}>
      <ApiProvider api={api}>
        <VpnProvider>
          <Screens />
        </VpnProvider>
      </ApiProvider>
    </SanProvider>
  )
}

function Screens() {
  const { networks, loading } = useVpn()
  const [joining, setJoining] = useState(false)
  if (networks === null) return <LoadingView loading={loading} />
  if (networks.length === 0) return <JoinScreen />
  if (joining) return <JoinScreen onBack={() => setJoining(false)} />
  return <Shell onJoin={() => setJoining(true)} />
}
