#!/usr/bin/env pwsh
# Fetch Wintun, vet, test, then build bin/san_vpn.exe (Windows), bin/san_vpn (Linux)
# and bin/san_vpn-linux-arm64, bin/san_vpn-linux-arm (Linux on ARM, e.g. a Raspberry Pi),
# and the Windows app, bin/san_vpn-desktop.exe (desktop/; its frontend needs Node).
# SAN_VPN_BIN=<dir> builds into another folder than bin.
$ErrorActionPreference = "Stop"

# Get-Tree <dir>: the text of each file under dir by its relative path, with
# LF line endings, to compare generated files with the committed ones.
function Get-Tree($dir) {
    $full = (Resolve-Path $dir).Path
    $tree = @{}
    foreach ($f in Get-ChildItem -Recurse -File $full) {
        $tree[$f.FullName.Substring($full.Length).Replace('\', '/')] = [IO.File]::ReadAllText($f.FullName).Replace("`r`n", "`n")
    }
    $tree
}

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $root
# wails3 and the app's stamped build files; removed at the end.
$work = Join-Path ([IO.Path]::GetTempPath()) ("san_vpn-desktop-" + [IO.Path]::GetRandomFileName())
$syso = Join-Path $root "desktop/wails_windows_amd64.syso"
try {
    # The release workflow passes the tag; a local build is stamped with the time.
    $version = if ($env:SAN_VPN_VERSION) { $env:SAN_VPN_VERSION } else { Get-Date -Format "yyyy.MM.dd-HHmm" }
    $bin = if ($env:SAN_VPN_BIN) { $env:SAN_VPN_BIN } else { "bin" }

    # The Windows build embeds wintun.dll (amd64), the driver library from
    # wintun.net. It is not checked in; fetch it once and pin its checksum.
    $wintunDir = "internal/osnet/wintun"
    $wintunURL = "https://www.wintun.net/builds/wintun-0.14.1.zip"
    $wintunSHA = "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51"
    if (-not (Test-Path "$wintunDir/wintun.dll")) {
        Write-Host "fetch wintun..."
        $tmp = Join-Path ([IO.Path]::GetTempPath()) "san_vpn-wintun"
        New-Item -ItemType Directory -Force -Path $tmp | Out-Null
        $zip = Join-Path $tmp "wintun.zip"
        Invoke-WebRequest -Uri $wintunURL -OutFile $zip
        $sum = (Get-FileHash -Algorithm SHA256 $zip).Hash.ToLower()
        if ($sum -ne $wintunSHA) { throw "wintun.zip checksum is $sum, want $wintunSHA" }
        Expand-Archive -Force -Path $zip -DestinationPath $tmp
        New-Item -ItemType Directory -Force -Path $wintunDir | Out-Null
        Copy-Item "$tmp/wintun/bin/amd64/wintun.dll" $wintunDir
        Copy-Item "$tmp/wintun/LICENSE.txt" $wintunDir
    }

    Write-Host "vet..."
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    Write-Host "test..."
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }

    # The Windows app is a Go module of its own, with a React frontend. Its main
    # package builds for Windows only, so it is vetted as windows/amd64.
    Set-Location (Join-Path $root "desktop")
    Write-Host "vet desktop..."
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "desktop go vet failed" }
    Remove-Item Env:GOOS, Env:GOARCH

    Write-Host "test desktop..."
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "desktop go test failed" }

    # wails3 at the version desktop/go.mod pins, built into the temp folder, so
    # nothing is installed; desktop/go.mod also picks the Go it needs.
    Write-Host "wails3..."
    New-Item -ItemType Directory -Force -Path $work | Out-Null
    $wailsVersion = go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3
    if ($LASTEXITCODE -ne 0) { throw "go list github.com/wailsapp/wails/v3 failed" }
    $env:GOBIN = $work
    go install "github.com/wailsapp/wails/v3/cmd/wails3@$wailsVersion"
    if ($LASTEXITCODE -ne 0) { throw "wails3 install failed" }
    Remove-Item Env:GOBIN
    $wails3 = (Get-ChildItem (Join-Path $work "wails3*") | Select-Object -First 1).FullName

    # The frontend builds from the committed bindings, so they must match the
    # Go side: made again in the temp folder and compared.
    Write-Host "check desktop bindings..."
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    & $wails3 generate bindings -ts -i -d (Join-Path $work "bindings") ./...
    if ($LASTEXITCODE -ne 0) { throw "wails3 generate bindings failed" }
    Remove-Item Env:GOOS, Env:GOARCH
    $made = Get-Tree (Join-Path $work "bindings")
    $kept = Get-Tree "frontend/bindings"
    $stale = @(@($made.Keys) + @($kept.Keys) | Sort-Object -Unique | Where-Object { $made[$_] -cne $kept[$_] })
    if ($stale.Count -gt 0) {
        throw "desktop/frontend/bindings is out of date ($($stale -join ', ')): run 'wails3 generate bindings -ts -i ./...' in desktop/ and commit it"
    }

    Write-Host "frontend..."
    Set-Location (Join-Path $root "desktop/frontend")
    npm ci --no-audit --no-fund
    if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
    npm run typecheck
    if ($LASTEXITCODE -ne 0) { throw "frontend typecheck failed" }
    npm test
    if ($LASTEXITCODE -ne 0) { throw "frontend tests failed" }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
    Set-Location $root

    New-Item -ItemType Directory -Force -Path $bin | Out-Null
    $ldflags = "-X main.version=$version"
    $env:CGO_ENABLED = "0"

    Write-Host "build windows/amd64..."
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -trimpath -ldflags $ldflags -o "$bin/san_vpn.exe" ./cmd/san_vpn
    if ($LASTEXITCODE -ne 0) { throw "windows build failed" }

    Write-Host "build linux/amd64..."
    $env:GOOS = "linux"; $env:GOARCH = "amd64"
    go build -trimpath -ldflags $ldflags -o "$bin/san_vpn" ./cmd/san_vpn
    if ($LASTEXITCODE -ne 0) { throw "linux build failed" }

    # A 64-bit Raspberry Pi OS, and a 32-bit one. ARMv6 runs on every Pi,
    # the Pi 1 and Zero included; ARMv7 would leave those out.
    Write-Host "build linux/arm64..."
    $env:GOARCH = "arm64"
    go build -trimpath -ldflags $ldflags -o "$bin/san_vpn-linux-arm64" ./cmd/san_vpn
    if ($LASTEXITCODE -ne 0) { throw "linux/arm64 build failed" }

    Write-Host "build linux/arm (ARMv6)..."
    $env:GOARCH = "arm"; $env:GOARM = "6"
    go build -trimpath -ldflags $ldflags -o "$bin/san_vpn-linux-arm" ./cmd/san_vpn
    if ($LASTEXITCODE -ne 0) { throw "linux/arm build failed" }

    # The Windows app. Its icon, manifest (requireAdministrator) and version
    # info go in through a .syso that wails3 makes. Windows wants that version
    # as four numbers: the first four in $version, so v0.7.0 is 0.7.0.0 and a
    # local 2026.12.31-1530 is 2026.12.31.1530. They go into copies in the temp
    # folder; build/windows stays as it is.
    Write-Host "build desktop windows/amd64..."
    $nums = @([regex]::Matches($version, '\d+') | Select-Object -First 4 | ForEach-Object {
            if ($_.Value.Length -gt 5) { 65535 } else { [Math]::Min([int]$_.Value, 65535) }
        })
    while ($nums.Count -lt 4) { $nums += 0 }
    $version4 = $nums -join "."
    $info = [IO.File]::ReadAllText((Join-Path $root "desktop/build/windows/info.json"))
    $info = [regex]::Replace($info, '("(file_version|product_version|FileVersion|ProductVersion)": *")[^"]*"', '${1}' + $version4 + '"')
    $manifest = [IO.File]::ReadAllText((Join-Path $root "desktop/build/windows/wails.exe.manifest"))
    $manifest = [regex]::Replace($manifest, '(?m)^.*name="com\.wargasipil\.sanvpn\.desktop".*$', {
            param($m) $m.Value -replace 'version="[^"]*"', ('version="' + $version4 + '"')
        })
    if ([regex]::Matches($info, [regex]::Escape('"' + $version4 + '"')).Count -ne 4 -or -not $manifest.Contains('version="' + $version4 + '"')) {
        throw "could not stamp $version4 into copies of desktop/build/windows/info.json and wails.exe.manifest"
    }
    [IO.File]::WriteAllText((Join-Path $work "info.json"), $info)
    [IO.File]::WriteAllText((Join-Path $work "wails.exe.manifest"), $manifest)
    $desktopExe = Join-Path (Resolve-Path $bin).Path "san_vpn-desktop.exe"
    Set-Location (Join-Path $root "desktop")
    & $wails3 generate syso -arch amd64 -icon build/windows/icon.ico `
        -manifest (Join-Path $work "wails.exe.manifest") -info (Join-Path $work "info.json") -out wails_windows_amd64.syso
    if ($LASTEXITCODE -ne 0) { throw "wails3 generate syso failed" }
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -tags production -trimpath -ldflags "-w -s -H windowsgui -X main.version=$version" -o $desktopExe .
    if ($LASTEXITCODE -ne 0) { throw "desktop build failed" }
    Set-Location $root
    Remove-Item $syso

    Write-Host "built $bin/san_vpn.exe, $bin/san_vpn, $bin/san_vpn-linux-arm64, $bin/san_vpn-linux-arm and $bin/san_vpn-desktop.exe ($version)"
}
finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:GOARM -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Remove-Item Env:GOBIN -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
    Remove-Item -Force $syso -ErrorAction SilentlyContinue
    Pop-Location
}
