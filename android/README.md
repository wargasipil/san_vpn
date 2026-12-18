# san_vpn on Android

The Android app is a Flutter UI over the same Go core that `san_vpn up` runs
on a PC, built with gomobile into an AAR. Everything Android is built in one
Docker image, so the PC that builds it gets no Flutter, Android SDK, NDK, JDK
or gomobile installed.

```
 Flutter UI ── Kotlin VpnService ── sanvpn.aar (Go: mobile/)
                   │  establish() → tun fd      │ WireGuard + the WebSocket to the relay
                   │  protect(fd) ◄─────────────┘ relay socket stays outside the VPN
                   ▼
           only 10.77.0.0/24 goes into the tunnel (split tunnel)
```

| Path | What it is |
|---|---|
| `android/Dockerfile` | the toolchain image: Flutter stable, Android SDK (one platform, one build-tools, platform-tools, one NDK), JDK 17, Go, gomobile/gobind; every version pinned at the top |
| `android/compose.yaml` | one `builder` service: repo mounted at `/src`, named volumes for Gradle, pub, Go modules, Go build cache and adb's key |
| `android/builder.sh` | the commands below, run inside the container |
| `mobile/` | the Go API the app calls (package `mobile`, Java class `com.wargasipil.sanvpn.mobile.Mobile`) |
| `android/app/` | the Flutter app (see "The app" below); `android/app/libs/sanvpn.aar` is the core, built by `core` |
| `android/app/android/` | the app's Android host: the Kotlin `VpnService`, the channels, Gradle |
| `android/version.sh` | the app's versionName/versionCode from a san_vpn tag |
| `android/build/` | APKs (`san_vpn-debug.apk`, `san_vpn-android.apk`); ignored by git |

## Build

Needs Docker Desktop and nothing else. From the repository root, in
PowerShell or any shell:

```powershell
docker compose -f android/compose.yaml build                  # the image, once (~15 min, 6.4 GB)
docker compose -f android/compose.yaml run --rm builder core  # Go core -> android/app/libs/sanvpn.aar (~1.5 min)
docker compose -f android/compose.yaml run --rm builder build # debug APK -> android/build/san_vpn-debug.apk
```

| Command | Does |
|---|---|
| `core` | `gomobile bind ./mobile` for `android/arm64,android/arm`, API 24, into `android/app/libs/sanvpn.aar` (about 6 MB); prints its classes and native libraries. `GOMOBILE_TARGETS=android/arm64` builds one ABI only, `VERSION=v0.4.0` stamps `Mobile.version()` |
| `build` | the Flutter app's debug APK (`flutter build apk --debug` in `android/app`), copied to `android/build/san_vpn-debug.apk`. Runs `core` first when the AAR is missing. `VERSION=v0.8.0-dev` names it (see "Versions") |
| `test` | `flutter analyze`, the Flutter tests (models, every screen, the screenshots) and the Kotlin unit tests (`gradlew :app:testDebugUnitTest`). `SKIP_GOLDENS=1` leaves the screenshot comparison out |
| `screens` | renders the four screens again into `android/app/test/goldens/*.png` (after a UI change; then look at them) |
| `release` | the release APK, signed with the keystore in `SANVPN_KEYSTORE` (see "Release signing"), to `android/build/san_vpn-android.apk`. Without a keystore it is left unsigned |
| `pair` | `adb pair` with the phone once: `ADB_PAIR=<ip>:<pairing port> ADB_CODE=<code>` |
| `install` | `adb connect` + `adb install -r` the debug APK: `ADB_TARGET=<ip>:<port>` |
| `toolcheck` | builds a throwaway `flutter create` app in the container's `/tmp`, to prove the toolchain end to end; writes nothing to the repo |
| `doctor` | `flutter doctor -v` and every tool's version |
| `shell` | a bash shell in the container, the repo at `/src` |

Environment variables go with `-e`, for example
`docker compose -f android/compose.yaml run --rm -e ADB_TARGET=192.168.1.20:41233 builder install`.

The first `build` downloads Gradle and the Android build plugins into the
`gradle` volume (about 3.6 GB); later builds reuse it.

The builder is held to 2 CPUs (`cpus` in compose.yaml) so the PC stays
usable while Gradle runs; a debug build of a fresh app takes about 8
minutes that way. Give it more with `$env:BUILDER_CPUS=4` before the
`docker compose` command.

## Install on the phone (wireless debugging)

There is no emulator: the app runs on the real phone. On the phone:
Settings > Developer options > Wireless debugging (Android 11+).

1. Pair once: tap **Pair device with pairing code**, then
   ```powershell
   docker compose -f android/compose.yaml run --rm -e ADB_PAIR=192.168.1.20:37001 -e ADB_CODE=123456 builder pair
   ```
   The key the phone now trusts lives in the `adb` volume, so this is once.
2. Install, with the address and port shown on the Wireless debugging screen
   (not the pairing port):
   ```powershell
   docker compose -f android/compose.yaml run --rm -e ADB_TARGET=192.168.1.20:41233 builder install
   ```

The container reaches the phone through Docker Desktop's network, so the
phone's Wi-Fi address works from the same LAN, and its san_vpn address
(10.77.0.x) works from anywhere once both the PC and the phone are up on the
network. Wireless debugging switches itself off when the phone leaves
Wi-Fi; `adb tcpip 5555` over USB once keeps adbd listening on port 5555
until the next reboot, on mobile data too.

## The app

Package `com.wargasipil.sanvpn`, Android 7.0 (API 24) and up, arm64 and
32-bit ARM. Four screens, as in the accepted mockup, with a bottom bar
Connect / Members / Settings once the phone has joined:

| Screen | What it does |
|---|---|
| Join | tap the dark square to scan the QR of `san_vpn relay invite <name> --qr` (camera via `mobile_scanner`), or paste the `sanvpn1_...` text; the phone name field starts as the phone's model. A scanned invite joins at once |
| Connect | the big toggle (Android asks for VPN consent the first time); state, "N of M members online", this phone's `name.vpn` and IP, the relay and its round trip, traffic, the only range that goes through the VPN (`10.77.0.0/24`), and `adb connect <ip>:5555` (tap copies). Once, while connected, a hint to let San VPN run unrestricted when the phone optimises its battery |
| Members | online dot (green online, amber asleep on demand, grey offline with "last seen"), IP, `name.vpn`, round trip (a ping, only to members that are online and awake, so it never wakes a sleeping one). A tap copies the address (the name with Names on, else the IP) and picks it for the `ssh user@name.vpn` line; the user is set with the pencil and kept |
| Settings | Always-on (opens Android's VPN settings), On demand + idle time, Names (DNS), version + update check against the latest GitHub release (opens the APK), the network, Leave network. With Names on and Private DNS set to a hostname, a warning: Android then sends every lookup to that host and `.vpn` names do not resolve |

Screenshots of the four screens, rendered without an emulator by the
golden tests: `android/app/test/goldens/{join,connect,members,settings}.png`.

How the pieces talk:

```
 Flutter (lib/)                Kotlin (android/app/src/main/kotlin/com/wargasipil/sanvpn)
 VpnController ── MethodChannel "com.wargasipil.sanvpn/core" ──► MainActivity ──► Mobile (Go)
               ◄── EventChannel "com.wargasipil.sanvpn/events" ── Core (Callback.onEvent)
                                                                SanVpnService (VpnService)
                                                                  establish() → fd → Mobile.up
                                                                  protect(fd) for Go's sockets
                                                                  NetworkWatch → Mobile.reconnect
```

- `SanVpnService` builds the tunnel from the profile: `addAddress(ip, 24)`,
  `addRoute(10.77.0.0, 24)` only (split tunnel), `setMtu(1420)`, and with
  Names on `addDnsServer(10.77.0.254)` + `addSearchDomain("vpn")`. It runs
  in the foreground with the ongoing notification "san_vpn · Connected ·
  10.77.0.5" and a Disconnect button.
- Always-on VPN and boot: the service declares `SUPPORTS_ALWAYS_ON`; Android
  starts it with no UI and it comes up from the saved profile. Turn it on
  in Settings › Always-on (Android's VPN screen, gear of San VPN).
- Network changes: `NetworkWatch` follows the phone's real network (the
  best "internet, not VPN" one). A switch (Wi-Fi to mobile data) calls
  `Mobile.reconnect()`, so the relay is redialled at once over the new
  network, and hands the new network's DNS servers to `setUpstreamDNS`.
- The key: `KeyVault` makes 32 random bytes once, keeps them wrapped by a
  non-exportable Android Keystore AES-GCM key, and passes them to `join`
  and `up`. `allowBackup` is off, so a backup never carries a membership
  that the new phone could not open anyway.
- Settings changes while connected restart the tunnel (the core reads
  them at `up`).

## The core's API (for the app)

All static methods of `com.wargasipil.sanvpn.mobile.Mobile`; results that
are more than a string or a number are JSON. Go's `int` is Java `long`.

| Call | Does |
|---|---|
| `setCallback(Callback)` | where events and `protect` go; set it first |
| `setUpstreamDNS("192.168.1.1,8.8.8.8")` | the name servers for every name outside the members' domain: the phone's own, from the underlying network's `LinkProperties.getDnsServers()`; empty = 1.1.1.1 and 8.8.8.8 |
| `profile(dataDir)` | the membership as JSON, or `""` before joining (show Join) |
| `join(invite, label, dataDir, key)` | trades the scanned `sanvpn1_...` text for membership; returns the profile JSON. `label` is the app's own name for the phone (may be empty): the name the network uses is the invite's, which the relay decides |
| `up(fd, dataDir, key)` | starts the member on the tunnel; `fd` is `establish().detachFd()` (Go owns and closes it). Returns at once; connecting shows in `state` events |
| `status()` | `{"state","error","name","ip","network","relay","since","idle_seconds","asleep_since","domain","dns_server","members","online","rx_bytes","tx_bytes"}` |
| `members()` | `[{"name","fqdn","ip","self","online","asleep","last_handshake","rx_bytes","tx_bytes"}]`, this phone first; `[]` while not up |
| `down()` | takes it down and closes the tunnel (the toggle, `onRevoke`) |
| `setIdle(seconds)` / `setDNS(bool)` | on demand (0 = stay connected, else at least `MinIdleSeconds`) and the members' names; kept in the profile, used at the next `up` (restart the tunnel) |
| `leave(dataDir)` | down, and forget the membership. The relay still lists the phone until its owner runs `san_vpn relay remove <name>` |
| `reconnect()` | drop the relay connection and dial again now (the phone's network changed); nothing when not up |
| `pingRelay()` | the relay's round trip in ms, on a protected socket; works up or down, never wakes an on-demand member |
| `version()` | the core's version |

`state` is one of `stopped`, `connecting`, `connected`, `asleep` (on demand,
relay connection closed until needed), `disconnected` (lost the relay,
redialling; `error` says why).

`Callback`:

- `onEvent(kind, json)`: `state` `{"state","error"}`; `members` the
  `members()` JSON when someone joins, leaves, comes online or goes
  offline; `traffic` `{"rx_bytes","tx_bytes"}` at most every 2 s while bytes
  move; `log` `{"level","message"}` at info and above. Called on Go's
  threads: post to the main thread before touching the UI.
- `protect(fd)`: call `VpnService.protect(fd.toInt())` and return its
  result. Every socket the core opens (the relay's WebSocket, its polls,
  forwarded DNS) goes through it before connecting, so none loops back into
  the tunnel. The app stays inside the VPN itself (no
  `addDisallowedApplication`), so it can reach the members too.

### Building the tunnel

From `profile()`:

```kotlin
val p = JSONObject(Mobile.profile(dataDir))
val b = Builder()
    .setSession("San VPN")
    .setMtu(Mobile.MTU.toInt())                          // 1420, as on a PC
    .addAddress(p.getString("ip"), p.getInt("prefix_len")) // 10.77.0.5/24
    .addRoute(network.address, network.prefix)          // p["network"]: only the overlay (split tunnel)
if (p.getBoolean("dns")) b.addDnsServer(p.getString("dns_server")) // 10.77.0.254
val fd = b.establish()!!.detachFd()
Mobile.up(fd.toLong(), dataDir, key)
```

With names on, every lookup on the phone goes to `dns_server`, inside the
tunnel: the core answers the members' names (`office.vpn`) itself and
forwards every other name to `setUpstreamDNS`'s servers on protected
sockets, so the internet keeps working, also while the relay is out of
reach. With names off, add no DNS server: the phone's DNS is untouched and
members are reached by address.

### The private key at rest

`profile.json` in `dataDir` holds the WireGuard private key sealed with
AES-256-GCM under `key`, 32 bytes the app supplies (bound to the profile's
public key); the plain key is never written. The app makes those 32 bytes
once at random, keeps them encrypted by a non-exportable Android Keystore
key (`KeyGenParameterSpec`, AES/GCM), and decrypts them to pass to `join` and
`up`. A wrong key fails with "cannot open the private key: wrong key". If
the Keystore key is lost (app data cleared, a new phone), the membership
cannot be opened: join again with a new invite.

## Tests

The app, in the builder (no phone, no emulator):

```powershell
docker compose -f android/compose.yaml run --rm builder test
```

- `test/models_test.dart`: the core's JSON, labels, the update check's
  version compare.
- `test/screens_test.dart`: every screen against a fake core
  (`test/fake_api.dart`): join by paste and by scan, a refused join, the
  toggle with consent refused and given, state and traffic events, the
  battery hint, members (pings only awake ones, tap copies, the ssh line and
  its user), names off copies IPs, every setting, update, Leave.
- `test/screenshots_test.dart`: the four screens as golden images, with
  Roboto and the Lucide font loaded so they are real screenshots.
- Kotlin (`android/app/src/test`): the tunnel spec from the profile JSON
  (split route, DNS only with names on), ping output parsing, the Private
  DNS rule, the notification title.

The core is tested on the PC, no phone or Docker needed:

```powershell
go test ./mobile ./internal/names
```

`mobile/mobile_test.go` runs a relay on 127.0.0.1, a desktop member and the
phone's member on a userspace network stack in place of Android's tunnel:
join from the invite text, the sealed key, packets both ways, the members'
names and a forwarded name, `status()`/`members()` JSON, the events, the
settings and `leave`. Only `tun_linux.go` (wrapping the fd) needs the phone.

## Versions

The app's version follows san_vpn's: `android/version.sh` turns a tag into
the versionName and versionCode, `(major*10000 + minor*100 + patch) * 100 +
n` with n = 99 for a release, the rc number for `-rcN`, 98 for a dev build.

| VERSION | versionName | versionCode |
|---|---|---|
| `v0.8.0` | 0.8.0 | 80099 |
| `v0.8.0-rc2` | 0.8.0-rc2 | 80002 |
| `v0.8.0-dev` | 0.8.0-dev.<UTC time> | 80098 |
| (empty) | last tag + `-dev.<time>`; 0.0.0 in the builder, which cannot see the submodule's git | ... |

The in-app update check compares only the numbers, so a dev build of
0.8.0 is not offered 0.8.0 itself. Debug builds are signed with the
builder's throwaway debug key (in the `adb` volume); a release APK cannot
be installed over a debug one (uninstall first).

## Release signing

Releases are built and signed by GitHub Actions: pushing a `v*` tag runs
`.github/workflows/release.yml`, whose `android` job builds the release APK
and attaches `san_vpn-android.apk` to the release (and its line to
`SHA256SUMS`). The key never enters the repository or the image.

1. Make the keystore once, in the builder (keytool comes with its JDK), and
   keep the file and its passwords somewhere safe: losing it means a new
   app id on Google Play.
   ```powershell
   docker compose -f android/compose.yaml run --rm --entrypoint bash builder -c "keytool -genkeypair -v -keystore /src/android/build/san_vpn-release.jks -alias sanvpn -keyalg RSA -keysize 4096 -validity 10000"
   ```
   It asks for the passwords and a name; the file lands in
   `android/build/` (ignored by git). Move it out of the repository after
   step 2.
2. Add four repository secrets (GitHub › Settings › Secrets and variables
   › Actions):

   | Secret | Value |
   |---|---|
   | `ANDROID_KEYSTORE_BASE64` | the .jks as base64 on one line: PowerShell `[Convert]::ToBase64String([IO.File]::ReadAllBytes("san_vpn-release.jks")) \| Set-Clipboard` |
   | `ANDROID_KEYSTORE_PASSWORD` | the store password |
   | `ANDROID_KEY_ALIAS` | `sanvpn` (the `-alias` above) |
   | `ANDROID_KEY_PASSWORD` | the key password; leave it out when it is the store's |

Without the secrets the `android` job only prints a notice ("Android APK
skipped") and the release is published with the PC binaries alone.

A signed release APK on the PC, the same way (the keystore must sit under
the repository folder, because only that is mounted):

```powershell
$env:SANVPN_KEYSTORE="/src/android/build/san_vpn-release.jks"; $env:SANVPN_KEYSTORE_PASSWORD="..."; $env:SANVPN_KEY_ALIAS="sanvpn"
docker compose -f android/compose.yaml run --rm -e VERSION=v0.8.0 builder release
```

The build is Play-ready: `applicationId com.wargasipil.sanvpn`, increasing
versionCodes, R8 with keep rules for the Go core (`proguard-rules.pro`).
For Google Play, upload an app bundle instead (`flutter build appbundle`
with the same variables) once the developer account exists.

## Disk and cleanup

The image is about 6.4 GB: Flutter with its Android engine 2.6 GB, the
Android SDK with the NDK 3.0 GB, JDK and Debian 0.4 GB, Go and gomobile
0.25 GB. The volumes grow with use: after the first app build Gradle holds
about 3.6 GB, adb 0.3 GB, Go build cache 0.2 GB, pub 0.15 GB. To remove all
of it:

```powershell
docker compose -f android/compose.yaml down --volumes --rmi all
```

## Toolchain versions

Pinned in the Dockerfile's `ARG`s: Flutter 3.50.3 (Dart 3.14.3), Go 1.26.12,
gomobile 2026-12-10, Android platform 36, build-tools 36.0.0, NDK r28c
(28.2.13676358, Flutter's default), cmdline-tools 24.0, JDK 17. Flutter's
defaults for a new app (compileSdk 36, minSdk 24, the NDK) come from
`FlutterExtension.kt` of that Flutter release: bump the image's platform and
NDK with Flutter. The core is bound for API 24 (`builder.sh`), the same
minSdk.
