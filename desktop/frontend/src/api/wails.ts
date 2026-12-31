// The real VpnApi: the Go service's generated bindings and the status event.
import { Browser, Clipboard, Events } from '@wailsio/runtime'
import { VPN } from '../../bindings/github.com/wargasipil/san_vpn/desktop'
import { Status as StatusEvent } from '../../bindings/events'
import type { VpnApi } from './types'

export const wailsApi: VpnApi = {
  info: () => VPN.Info(),
  networks: async () => (await VPN.Networks()) ?? [],
  use: (profile) => VPN.Use(profile),
  join: (invite, profile) => VPN.Join(invite, profile),
  leave: (profile) => VPN.Leave(profile),
  connect: (profile) => VPN.Connect(profile),
  disconnect: () => VPN.Disconnect(),
  status: () => VPN.Status(),
  onStatus: (callback) => Events.On(StatusEvent, (event) => callback(event.data)),
  setIdle: (profile, seconds) => VPN.SetIdle(profile, seconds),
  setNames: (profile, on) => VPN.SetNames(profile, on),
  pingRelay: (profile) => VPN.PingRelay(profile),
  checkUpdate: () => VPN.CheckUpdate(),
  logs: async () => (await VPN.Logs()) ?? [],
  readClipboard: () => Clipboard.Text(),
  openUrl: (url) => Browser.OpenURL(url),
}
