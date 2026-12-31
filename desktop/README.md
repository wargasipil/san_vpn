# San VPN for Windows

The desktop app: a window that joins this machine to San VPN networks and
brings one up inside its own process. It is the second flavour beside the
`san_vpn` CLI, for Windows members; the design is in the parent repository's
`docs/external_repo/san_vpn.md`, section "Windows app.".

- **Same memberships as the CLI.** It reads and writes the CLI's node
  directory, `C:\ProgramData\san_vpn`: `node.json` and `status.json` per
  profile and `profile.json` for the current one. A network joined in one
  shows in the other. The app keeps its own settings (names on or off, the
  last domain seen) in `desktop.json` beside each `node.json`.
- **One tunnel at a time.** The app writes the same `status.json` as
  `san_vpn up`, so `up` refuses while the app is connected, and the app
  refuses while `up` or a service (`san_vpn service install`) runs.
- **Administrator at launch.** The manifest asks for `requireAdministrator`:
  one UAC prompt per launch, then the tunnel runs in the app, and closing the
  window ends it. There is no service and no tray icon.

## Layout

```
desktop/
  main.go                 the window, the Wails app, the embedded frontend
  vpn.go                  the Wails service the frontend calls, and the status event
  internal/core/          everything the app does, without Wails: networks, join,
                          leave, connect, status, settings, relay ping, update check
  build/windows/          icon, version info and manifest, made into a .syso
  frontend/               React + TypeScript + Vite with San UI Kit; bindings/ is generated
```

It is its own Go module, `github.com/wargasipil/san_vpn/desktop`, with
`replace github.com/wargasipil/san_vpn => ../`, so it can use san_vpn's
`internal/` packages while Wails stays out of san_vpn's `go.mod`.

## Screens

The window (480 x 760, at least 420 x 600) shows the Android app's screens,
built with San UI Kit (`@wargasipil/san-ui-kit`: light and dark, English
and Indonesian, every text in `src/i18n/messages.ts`):

- **Join** (`screens/join`): paste an invite, name the profile, join. Until
  this machine has a network it is the only screen; later ones open from
  the network picker.
- **The header** (`parts/AppHeader`, `parts/NetworkPicker`): this machine's
  networks (the CLI's profiles), switching the current one, and Join. It
  does not switch while this app has a network up.
- **Connect** (`screens/connect`): the power button, the state, this
  machine's address, the relay's round trip. While `san_vpn up` or the
  service runs a network it says which (pid or service name) and offers no
  Connect.
- **Members** (`screens/members`): each member online, asleep or offline,
  its address, and an `ssh user@name.vpn` line to copy (the SSH user is kept
  in the window's localStorage).
- **Settings** (`screens/settings`): the on-demand idle time (0, or at least
  30 s) and names, saved from the kit's save bar and applied at the next
  Connect; the version and Check for update (it only shows the release
  page); the recent log; Leave network, after a confirmation.

The screens reach the Go side only through `src/api`: `types.ts` is the
`VpnApi` interface, `wails.ts` the real one over the bindings, `fake.ts` an
in-memory one for the tests and the preview. Components get it from
`ApiProvider`.

## Preview in a browser

```sh
cd frontend && npm run dev:fake -- --port 5187
```

runs the screens on the fake backend (Vite's `fake` mode; a build never
includes it). `?scenario=empty`, `connected`, `elsewhere`, `service` or
`notadmin` picks its starting state.

## Build

san_vpn's `build.ps1` and `build.sh` build it as `bin/san_vpn-desktop.exe`,
beside the CLI, on Windows or on Linux (the release builds it on Ubuntu).
They need Go and Node 24, and fetch Wintun into `../internal/osnet/wintun/`
first. Their steps, from this folder:

1. `GOOS=windows GOARCH=amd64 go vet ./...` and `go test ./...`.
2. `wails3`, built into a temp folder at the version `go.mod` pins
   (`GOBIN=<temp> go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`),
   so nothing is installed. Run from here, `go.mod` also picks Go 1.26, which
   wails3 needs, when the system Go is older.
3. The bindings made again into the temp folder
   (`GOOS=windows wails3 generate bindings -ts -i -d <temp>/bindings ./...`)
   and compared with `frontend/bindings`, line endings aside; a difference
   stops the build.
4. `npm ci`, `npm run typecheck`, `npm test` and `npm run build` in
   `frontend/`.
5. The version stamped into copies of `build/windows/info.json` and
   `wails.exe.manifest` in the temp folder. Windows wants four numbers there:
   the first four in the build's version, so `v0.7.0` is `0.7.0.0` and a
   local `2026.12.31-1530` is `2026.12.31.1530`. The committed files keep
   `0.1.0`.
6. The `.syso` from those copies and the icon, the exe, then the `.syso`
   deleted (it is git-ignored too):

```sh
wails3 generate syso -arch amd64 -icon build/windows/icon.ico \
  -manifest <temp>/wails.exe.manifest -info <temp>/info.json \
  -out wails_windows_amd64.syso
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags production -trimpath \
  -ldflags "-w -s -H windowsgui -X main.version=v1.2.3" \
  -o ../bin/san_vpn-desktop.exe .
```

The main package (`main.go`, `vpn.go`) builds on Windows only: elsewhere
Wails needs cgo with GTK and WebKit, and the app is for Windows. So on Linux
`go vet ./...` and `go test ./...` check `internal/core` alone, which is what
the monorepo's test run does; `GOOS=windows` brings `main` back in, for vet
and for the bindings generator.

`go version -m` on the exe shows no `-ldflags`, so no version: `-trimpath`
leaves them out of the build info. The version shows in the app's Settings,
and the four numbers in the exe's properties.

After changing a method of `VPN` or a type it returns, regenerate the
frontend's bindings and commit them, so the frontend builds without `wails3`:

```sh
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 generate bindings -ts -i ./...
```

That is on Windows. On Linux the generator needs `GOOS=windows` to see the
main package, and `GOOS=windows go run` would build wails3 itself for
Windows, so install it into a folder first and run it from there, as
`build.sh` does.

## Check

```sh
go vet ./... && go test -count=1 ./...
GOOS=windows go vet ./...        # main.go and vpn.go too, from Linux (needs Wintun fetched)
cd frontend && npm run typecheck && npm test && npm run build
```

The Go tests run unelevated: a fake stands in for the tunnel, and joining
talks to a real relay on 127.0.0.1. The frontend's tests (vitest, Testing
Library, jsdom) render the whole app on the fake backend.
