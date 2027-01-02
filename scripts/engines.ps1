param([switch]$XrayOnly, [string]$XrayCommit='676eaf66f8f05d4d558ee7a74b4736623d3feeb9', [string]$XrayPatch='xray.patch', [string]$OutputDirectory='')
$ErrorActionPreference='Stop'
$root=(Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$out=if($OutputDirectory){ $OutputDirectory } else { Join-Path $root 'runtime/bin/windows-amd64' }
New-Item -ItemType Directory -Force $out | Out-Null
function Build-ConnectEngine($name, $repository, $commit, $entrypoint, $patchName="$name.patch") {
 $source = Join-Path $root ".tmp/connect-engine-$name-$commit"
 if (!(Test-Path (Join-Path $source '.git'))) {
  New-Item -ItemType Directory -Force $source | Out-Null
  git -C $source init -q
  if ($LASTEXITCODE) { throw "Cannot initialize $name source" }
 }
 git -C $source config core.autocrlf false
 if ($LASTEXITCODE) { throw "Cannot configure $name source line endings" }
 git -C $source fetch --depth 1 $repository $commit
 if ($LASTEXITCODE) { throw "Cannot fetch $name source" }
 git -C $source checkout --force --detach $commit
 if ($LASTEXITCODE) { throw "Cannot check out $name source" }
 $patch = Join-Path $PSScriptRoot "engine-patches/$patchName"
 # The scratch checkout may already contain the new source files from a previous build.
 git -C $source apply --index $patch
 if ($LASTEXITCODE) { throw "Cannot apply $name telemetry patch" }
 $policy = Join-Path $source 'internal/routepolicy'
 New-Item -ItemType Directory -Force $policy | Out-Null
 Copy-Item (Join-Path $root 'internal/routepolicy/*.go') $policy
 Push-Location $source
 try {
  go build -trimpath -buildvcs=false -ldflags '-s -w' -o (Join-Path $out "$name.exe") $entrypoint
  if ($LASTEXITCODE) { throw "Cannot build $name" }
 } finally {
  Pop-Location
 }
 $licenseName = if ($name -eq 'xray') { 'Xray-LICENSE.txt' } else { 'TSudoku-LICENSE.txt' }
 Copy-Item -LiteralPath (Join-Path $source 'LICENSE') -Destination (Join-Path $out $licenseName)
}
$env:CGO_ENABLED = '0'
Build-ConnectEngine 'xray' 'https://github.com/XTLS/Xray-core.git' $XrayCommit './main' $XrayPatch
if($XrayOnly){return}
Build-ConnectEngine 'tsudoku' 'https://github.com/SUDOKU-ASCII/tsudoku.git' '853aaf6ea9e3bf03cf75402841efc94bb65f7e95' './cmd/tsudoku'
$scratch = Join-Path $root '.tmp/connect-geo'
New-Item -ItemType Directory -Force $scratch | Out-Null
$geoVersion='202611252204'
$geoFiles=@{
 'geoip.dat'='d4ec4c5e5d5a38c1399964ea9fd8c94288426a3b31b483904b67819fc07f4466'
 'geosite.dat'='ba10794ee0d5584176b574694ceb508316e9080cd8b9c3e6fd62f441e044f16e'
}
foreach($name in $geoFiles.Keys) {
 $file=Join-Path $scratch $name
 Invoke-WebRequest "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/download/$geoVersion/$name" -OutFile $file
 if((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $geoFiles[$name]){throw "$name checksum mismatch"}
}
foreach($name in $geoFiles.Keys) {
 Copy-Item -LiteralPath (Join-Path $scratch $name) -Destination $out
}
Set-Content -LiteralPath (Join-Path $out 'geo-version.txt') -Value $geoVersion -Encoding ascii
