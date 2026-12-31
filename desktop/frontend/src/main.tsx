import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App'
import type { VpnApi } from './api/types'

// pickApi is the Go side through the Wails bindings, or, in the `fake` mode
// of `npm run dev:fake` only, the in-memory fake (?scenario=empty, connected,
// elsewhere, service or notadmin picks its state). A build is never in that
// mode, so the fake and its data stay out of the app.
async function pickApi(): Promise<VpnApi> {
  if (import.meta.env.MODE === 'fake') {
    const { createFakeApi, scenarioFrom } = await import('./api/fake')
    return createFakeApi({ scenario: scenarioFrom(location.search), delayMs: 400 })
  }
  const { wailsApi } = await import('./api/wails')
  return wailsApi
}

void pickApi().then((api) => {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App api={api} />
    </StrictMode>,
  )
})
