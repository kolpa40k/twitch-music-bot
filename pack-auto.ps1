$ErrorActionPreference='Stop'
Set-Location $PSScriptRoot
if (!(Test-Path '.\TwitchMusicBot.exe')) {throw 'Build the bot first.'}
if (!(Test-Path '.\WebView2Loader.dll')) {throw 'Missing loader.'}
$work=Join-Path ([IO.Path]::GetTempPath()) ('tmb09-'+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory $work | Out-Null
try {
 if (!(Test-Path '.\ffmpeg.exe')) {
  Write-Host 'Downloading FFmpeg automatically (build PC only)...'
  & curl.exe --fail --location --retry 2 --output "$work\ffmpeg.zip" 'https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip'
  if ($LASTEXITCODE -ne 0) {throw 'FFmpeg download failed'}
  Expand-Archive "$work\ffmpeg.zip" "$work\ffmpeg"
  $ff=Get-ChildItem "$work\ffmpeg" -Filter ffmpeg.exe -Recurse | Select-Object -First 1
  if (!$ff) {throw 'FFmpeg archive missing exe'}
  Copy-Item $ff.FullName '.\ffmpeg.exe'
 }
 $filters= & .\ffmpeg.exe -hide_banner -filters 2>$null | Out-String
 if ($filters -notmatch '\bgfxcapture\b') {throw 'FFmpeg must include gfxcapture'}
 $enc= & .\ffmpeg.exe -hide_banner -encoders 2>$null | Out-String
 if ($enc -notmatch '\blibx264\b') {throw 'FFmpeg must include libx264 fallback'}
 & curl.exe --fail --location --retry 2 --output "$work\WebView2Setup.exe" 'https://go.microsoft.com/fwlink/p/?LinkId=2124703'
 if ($LASTEXITCODE -ne 0) {throw 'WebView2 installer download failed'}
 $sig=Get-AuthenticodeSignature "$work\WebView2Setup.exe"
 if ($sig.Status -ne 'Valid' -or $sig.SignerCertificate.Subject -notmatch 'Microsoft') {throw 'WebView2 installer signature invalid'}
 Copy-Item '.\portable\launcher.go.txt' "$work\launcher.go"
 Compress-Archive -LiteralPath @('.\TwitchMusicBot.exe','.\ffmpeg.exe','.\WebView2Loader.dll',"$work\WebView2Setup.exe") -DestinationPath "$work\payload.zip" -CompressionLevel Fastest
 $env:GOOS='windows';$env:GOARCH='amd64';$env:CGO_ENABLED='0';$env:GO111MODULE='off'
 & go build -trimpath -ldflags '-s -w -H=windowsgui' -o "$PSScriptRoot\TwitchMusicBot-Portable.exe" "$work\launcher.go"
 if ($LASTEXITCODE -ne 0) {throw 'Portable build failed'}
 Write-Host 'READY: TwitchMusicBot-Portable.exe' -ForegroundColor Green
} finally {Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue}
