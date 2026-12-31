#!/usr/bin/env bash
# Fetch Wintun, vet, test, then build bin/san_vpn.exe (Windows), bin/san_vpn (Linux)
# and bin/san_vpn-linux-arm64, bin/san_vpn-linux-arm (Linux on ARM, e.g. a Raspberry Pi),
# and the Windows app, bin/san_vpn-desktop.exe (desktop/; its frontend needs Node).
# SAN_VPN_BIN=<dir> builds into another folder than bin.
set -euo pipefail

cd "$(dirname "$0")"
# The release workflow passes the tag; a local build is stamped with the time.
version="${SAN_VPN_VERSION:-$(date +%Y.%m.%d-%H%M)}"
bin="${SAN_VPN_BIN:-bin}"

# native <path>: the path as native Windows programs (go, wails3) read it
# under Git Bash; elsewhere the path itself.
native() {
    if command -v cygpath >/dev/null; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

# The Windows build embeds wintun.dll (amd64), the driver library from
# wintun.net. It is not checked in; fetch it once and pin its checksum.
wintun_dir=internal/osnet/wintun
wintun_url=https://www.wintun.net/builds/wintun-0.14.1.zip
wintun_sha=07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
if [ ! -f "$wintun_dir/wintun.dll" ]; then
    echo "fetch wintun..."
    command -v unzip >/dev/null || { echo "build.sh needs unzip to unpack wintun.zip" >&2; exit 1; }
    tmp="$(native "$(mktemp -d)")"
    trap 'rm -rf "$tmp"' EXIT
    curl -fsSL -o "$tmp/wintun.zip" "$wintun_url"
    echo "$wintun_sha  $tmp/wintun.zip" | sha256sum -c --quiet
    unzip -q "$tmp/wintun.zip" -d "$tmp"
    mkdir -p "$wintun_dir"
    cp "$tmp/wintun/bin/amd64/wintun.dll" "$tmp/wintun/LICENSE.txt" "$wintun_dir/"
fi

echo "vet..."
go vet ./...

echo "test..."
go test ./...

# The Windows app is a Go module of its own, with a React frontend. Its main
# package builds for Windows only, so it is vetted as windows/amd64.
echo "vet desktop..."
(cd desktop && GOOS=windows GOARCH=amd64 go vet ./...)

echo "test desktop..."
(cd desktop && go test ./...)

# wails3 at the version desktop/go.mod pins, built into a temp folder, so
# nothing is installed; desktop/go.mod also picks the Go it needs.
work="$(native "$(mktemp -d)")"
trap 'rm -rf "${tmp:-}" "$work" desktop/wails_windows_amd64.syso' EXIT
echo "wails3..."
wails_version="$(cd desktop && go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)"
(cd desktop && GOBIN="$work" go install "github.com/wailsapp/wails/v3/cmd/wails3@${wails_version}")
wails3="$work/wails3"

# The frontend builds from the committed bindings, so they must match the
# Go side: made again in the temp folder and compared.
echo "check desktop bindings..."
(cd desktop && GOOS=windows GOARCH=amd64 "$wails3" generate bindings -ts -i -d "$work/bindings" ./...)
if ! diff -r --strip-trailing-cr "$work/bindings" desktop/frontend/bindings; then
    echo "desktop/frontend/bindings is out of date: run \`wails3 generate bindings -ts -i ./...\` in desktop/ and commit it" >&2
    exit 1
fi

echo "frontend..."
(cd desktop/frontend && npm ci --no-audit --no-fund && npm run typecheck && npm test && npm run build)

mkdir -p "$bin"
ldflags="-X main.version=${version}"
export CGO_ENABLED=0

echo "build windows/amd64..."
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "${ldflags}" -o "$bin/san_vpn.exe" ./cmd/san_vpn

echo "build linux/amd64..."
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "${ldflags}" -o "$bin/san_vpn" ./cmd/san_vpn

# A 64-bit Raspberry Pi OS, and a 32-bit one. ARMv6 runs on every Pi,
# the Pi 1 and Zero included; ARMv7 would leave those out.
echo "build linux/arm64..."
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "${ldflags}" -o "$bin/san_vpn-linux-arm64" ./cmd/san_vpn

echo "build linux/arm (ARMv6)..."
GOOS=linux GOARCH=arm GOARM=6 go build -trimpath -ldflags "${ldflags}" -o "$bin/san_vpn-linux-arm" ./cmd/san_vpn

# The Windows app. Its icon, manifest (requireAdministrator) and version
# info go in through a .syso that wails3 makes. Windows wants that version
# as four numbers: the first four in $version, so v0.7.0 is 0.7.0.0 and a
# local 2026.12.31-1530 is 2026.12.31.1530. They go into copies in the temp
# folder; build/windows stays as it is.
echo "build desktop windows/amd64..."
nums=()
for n in $(printf '%s\n' "$version" | grep -o '[0-9]\+' | head -n 4); do
    if [ ${#n} -gt 5 ] || [ $((10#$n)) -gt 65535 ]; then n=65535; fi
    nums+=("$((10#$n))")
done
while [ ${#nums[@]} -lt 4 ]; do nums+=(0); done
version4="$(IFS=.; echo "${nums[*]}")"
sed -E "s/(\"(file_version|product_version|FileVersion|ProductVersion)\": *\")[^\"]*\"/\1${version4}\"/" \
    desktop/build/windows/info.json > "$work/info.json"
sed -E "/name=\"com\.wargasipil\.sanvpn\.desktop\"/ s/version=\"[^\"]*\"/version=\"${version4}\"/" \
    desktop/build/windows/wails.exe.manifest > "$work/wails.exe.manifest"
if [ "$(grep -cF "\"${version4}\"" "$work/info.json")" != 4 ] || ! grep -qF "version=\"${version4}\"" "$work/wails.exe.manifest"; then
    echo "could not stamp ${version4} into copies of desktop/build/windows/info.json and wails.exe.manifest" >&2
    exit 1
fi
desktop_exe="$(native "$(cd "$bin" && pwd)")/san_vpn-desktop.exe"
(
    cd desktop
    "$wails3" generate syso -arch amd64 -icon build/windows/icon.ico \
        -manifest "$work/wails.exe.manifest" -info "$work/info.json" -out wails_windows_amd64.syso
    GOOS=windows GOARCH=amd64 go build -tags production -trimpath \
        -ldflags "-w -s -H windowsgui -X main.version=${version}" -o "$desktop_exe" .
)
rm -f desktop/wails_windows_amd64.syso

echo "built $bin/san_vpn.exe, $bin/san_vpn, $bin/san_vpn-linux-arm64, $bin/san_vpn-linux-arm and $bin/san_vpn-desktop.exe (${version})"
