$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Push-Location $root
try {
 $assets = Join-Path $root '.tmp/live-updater'
 $old = Join-Path $assets '1.6.4'
 $candidate = Join-Path $assets '1.6.5'
 $future = Join-Path $assets '1.6.6'
 foreach ($dir in @($old, $candidate, $future)) {
  New-Item -ItemType Directory -Force $dir | Out-Null
 }
 gh release download v1.6.4 --repo sanderstripa/connect --dir $old --clobber
 if ($LASTEXITCODE) { throw 'Cannot download the released 1.6.4 binaries' }
 Expand-Archive -LiteralPath (Join-Path $old 'Connect-1.6.4-Release-x64.zip') -DestinationPath $old -Force
 Copy-Item (Join-Path $old 'Connect-1.6.4-Release-x64.exe') (Join-Path $old 'Uninstall.exe')
 Copy-Item build/bin/Connect.exe (Join-Path $candidate 'Connect.exe')
 Copy-Item build/bin/Connect-Setup.exe (Join-Path $candidate 'Connect-1.6.5-Release-x64.exe')
 Copy-Item build/bin/Connect-Setup.exe (Join-Path $candidate 'Uninstall.exe')
 Copy-Item build/bin/Connect-Chrome.zip (Join-Path $candidate 'Connect-Chrome.zip')
 Compress-Archive (Join-Path $candidate 'Connect.exe') (Join-Path $candidate 'Connect-1.6.5-Release-x64.zip') -Force

 # Build an unpublished successor package to exercise 1.6.5's own updater.
 $futureExe = Join-Path $future 'Connect.exe'
 go build -tags production -trimpath -buildvcs=false '-ldflags=-w -s -H windowsgui -X github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates.AppVersion=1.6.6' -o $futureExe .
 if ($LASTEXITCODE) { throw 'Test successor build failed' }
 $extension = Join-Path $future 'extension'
 New-Item -ItemType Directory -Force $extension | Out-Null
 Copy-Item -Recurse extension/* $extension
 $manifest = Join-Path $extension 'manifest.json'
 $content = Get-Content $manifest -Raw | ConvertFrom-Json
 $content.version = '1.6.6'
 $content | ConvertTo-Json -Depth 20 | Set-Content $manifest -Encoding utf8
 Compress-Archive (Join-Path $extension '*') (Join-Path $future 'Connect-Chrome.zip') -Force
 Compress-Archive $futureExe (Join-Path $future 'Connect-1.6.6-Release-x64.zip') -Force
 & ./scripts/build-connect-installer.ps1 -PayloadPath $futureExe -Version '1.6.6' -OutFile (Join-Path $future 'Connect-1.6.6-Release-x64.exe') -ExtensionPath $extension

 $env:CONNECT_TEST_XRAY_BIN = (Resolve-Path runtime/bin/windows-amd64/xray.exe).Path
 $env:CONNECT_TEST_TUN_FIXTURE_BIN = Join-Path $assets 'vpn-fixture.test.exe'
 go test -c -o $env:CONNECT_TEST_TUN_FIXTURE_BIN ./internal/core
 if ($LASTEXITCODE) { throw 'Windows VPN fixture build failed' }
 $env:CONNECT_TEST_UPDATE_ASSETS = $assets
 go test . -run '^TestWindowsLiveApplicationUpdate$' -count=1 -v -timeout 8m
 if ($LASTEXITCODE) { throw 'End-to-end Windows update failed' }
} finally {
 Pop-Location
}
