$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$arch = (& go env GOARCH).Trim()
$rid = switch ($arch) { 'amd64' { 'win-x64' } '386' { 'win-x86' } 'arm64' { 'win-arm64' } default { throw "Unsupported GOARCH: $arch" } }
if (Test-Path '.\WebView2Loader.dll') { Write-Host 'WebView2Loader.dll already exists.'; exit 0 }
$version = '1.0.2903.40'
$temp = Join-Path ([System.IO.Path]::GetTempPath()) ('tmb-webview-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    $zip = Join-Path $temp 'sdk.zip'
    $url = "https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/$version/microsoft.web.webview2.$version.nupkg"
    Write-Host 'Downloading official Microsoft WebView2 loader from NuGet...'
    & curl.exe --fail --location --max-time 120 --output $zip $url
    if ($LASTEXITCODE -ne 0) { throw 'Could not download WebView2 SDK.' }
    Expand-Archive -Path $zip -DestinationPath (Join-Path $temp 'sdk')
    $dll = Join-Path $temp "sdk\runtimes\$rid\native\WebView2Loader.dll"
    if (!(Test-Path $dll)) { throw "Loader not found: $dll" }
    Copy-Item $dll '.\WebView2Loader.dll'
    Write-Host 'WebView2Loader.dll ready.'
} finally { Remove-Item -Recurse -Force $temp -ErrorAction SilentlyContinue }
