$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$files = @('TwitchMusicBot.exe','ffmpeg.exe','WebView2Loader.dll')
foreach ($f in $files) { if (!(Test-Path -LiteralPath $f -PathType Leaf)) { throw "Missing $f. Copy the working v0.8 binaries next to this script." } }
if (!(Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go is required on the packing PC only.' }
$filters = & .\ffmpeg.exe -hide_banner -filters 2>$null | Out-String
if ($filters -notmatch '\bgfxcapture\b') { throw 'This FFmpeg does not support gfxcapture.' }
$helpText = & .\ffmpeg.exe -hide_banner -h filter=gfxcapture 2>$null | Out-String
if ($helpText -notmatch '\bcrop_left\b') { throw 'This FFmpeg does not support crop_left.' }
$temp = Join-Path ([IO.Path]::GetTempPath()) ('tmb-pack-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
 Copy-Item -LiteralPath '.\launcher.go' -Destination $temp
 Compress-Archive -LiteralPath $files -DestinationPath (Join-Path $temp 'payload.zip') -CompressionLevel Optimal
 $env:GOOS='windows'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'; $env:GO111MODULE='off'
 $output=Join-Path $PSScriptRoot 'TwitchMusicBot-Portable.exe'
 & go build -trimpath -ldflags '-s -w -H=windowsgui' -o $output (Join-Path $temp 'launcher.go')
 if ($LASTEXITCODE -ne 0) { throw 'Portable launcher build failed.' }
 Write-Host "READY: $output" -ForegroundColor Green
} finally { Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue }
