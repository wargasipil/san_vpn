// The one seam between the screens and the Go side: every call the app makes
// goes through a VpnApi. The real one (wails.ts) calls the generated
// bindings; the fake one (fake.ts) keeps everything in memory for the tests
// and the browser preview (`npm run dev:fake`).
import type { Info, Member, Network, Status, Update } from '../../bindings/github.com/wargasipil/san_vpn/desktop/internal/core'

export type { Info, Member, Network, Status, Update }

export interface VpnApi {
  info(): Promise<Info>
  networks(): Promise<Network[]>
  use(profile: string): Promise<void>
  join(invite: string, profile: string): Promise<Network>
  leave(profile: string): Promise<void>
  connect(profile: string): Promise<void>
  disconnect(): Promise<void>
  status(): Promise<Status>
  // onStatus calls back with each status the Go side sends; it returns the
  // function that stops it.
  onStatus(callback: (status: Status) => void): () => void
  setIdle(profile: string, seconds: number): Promise<void>
  setNames(profile: string, on: boolean): Promise<void>
  pingRelay(profile: string): Promise<number>
  checkUpdate(): Promise<Update>
  logs(): Promise<string[]>
  // The window's own helpers: the clipboard and the system browser.
  readClipboard(): Promise<string>
  openUrl(url: string): Promise<void>
}

// errorText is what an error from the Go side says: Wails rejects with an
// Error whose message is the Go error's text.
export function errorText(error: unknown): string {
  if (error instanceof Error) return error.message
  if (typeof error === 'object' && error !== null && 'message' in error) return String(error.message)
  return String(error)
}
