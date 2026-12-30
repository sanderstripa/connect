$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Push-Location $root
try {
 $assets = Join-Path $root '.tmp/live-updater'
 $current = [version]((Get-Content .github/release-version -Raw).Trim().TrimStart('v'))
 $previous = "{0}.{1}.{2}" -f $current.Major, $current.Minor, ($current.Build - 1)
 $next = "{0}.{1}.{2}" -f $current.Major, $current.Minor, ($current.Build + 1)
 $old = Join-Path $assets $previous
 $candidate = Join-Path $assets ($current.ToString())
 $future = Join-Path $assets $next
 foreach ($dir in @($old, $candidate, $future)) {
  New-Item -ItemType Directory -Force $dir | Out-Null
 }
 gh release download "v$previous" --repo sanderstripa/connect --dir $old --clobber
 if ($LASTEXITCODE) { throw "Cannot download the released $previous binaries" }
 Expand-Archive -LiteralPath (Join-Path $old "Connect-$previous-Release-x64.zip") -DestinationPath $old -Force
 Copy-Item (Join-Path $old "Connect-$previous-Release-x64.exe") (Join-Path $old 'Uninstall.exe')
 Copy-Item build/bin/Connect.exe (Join-Path $candidate 'Connect.exe')
 Copy-Item build/bin/Connect-Setup.exe (Join-Path $candidate "Connect-$current-Release-x64.exe")
 Copy-Item build/bin/Connect-Setup.exe (Join-Path $candidate 'Uninstall.exe')
 Copy-Item build/bin/Connect-Chrome.zip (Join-Path $candidate 'Connect-Chrome.zip')
 Compress-Archive (Join-Path $candidate 'Connect.exe') (Join-Path $candidate "Connect-$current-Release-x64.zip") -Force

 # Build an unpublished successor package to exercise the candidate's updater.
 $futureExe = Join-Path $future 'Connect.exe'
 go build -tags production -trimpath -buildvcs=false "-ldflags=-w -s -H windowsgui -X github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates.AppVersion=$next" -o $futureExe .
 if ($LASTEXITCODE) { throw 'Test successor build failed' }
 $extension = Join-Path $future 'extension'
 New-Item -ItemType Directory -Force $extension | Out-Null
 Copy-Item -Recurse extension/* $extension
 $manifest = Join-Path $extension 'manifest.json'
 $content = Get-Content $manifest -Raw | ConvertFrom-Json
 $content.version = $next
 $content | ConvertTo-Json -Depth 20 | Set-Content $manifest -Encoding utf8
 Compress-Archive (Join-Path $extension '*') (Join-Path $future 'Connect-Chrome.zip') -Force
 Compress-Archive $futureExe (Join-Path $future "Connect-$next-Release-x64.zip") -Force
 & ./scripts/build-connect-installer.ps1 -PayloadPath $futureExe -Version $next -OutFile (Join-Path $future "Connect-$next-Release-x64.exe") -ExtensionPath $extension

 $env:CONNECT_TEST_XRAY_BIN = (Resolve-Path runtime/bin/windows-amd64/xray.exe).Path
 $env:CONNECT_TEST_TUN_FIXTURE_BIN = Join-Path $assets 'vpn-fixture.test.exe'
 go test -c -o $env:CONNECT_TEST_TUN_FIXTURE_BIN ./internal/core
 if ($LASTEXITCODE) { throw 'Windows VPN fixture build failed' }
 $env:CONNECT_TEST_UPDATE_ASSETS = $assets
 $env:CONNECT_TEST_UPDATE_FROM = $previous
 $env:CONNECT_TEST_UPDATE_NEXT = $next
 go test . -run '^TestWindowsLiveApplicationUpdate$' -count=1 -v -timeout 8m
 if ($LASTEXITCODE) { throw 'End-to-end Windows update failed' }
} finally {
 Pop-Location
}
