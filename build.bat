@echo off
setlocal
cd /d "%~dp0"
where go >nul 2>&1 || (echo Go not found. & pause & exit /b 1)
where gcc >nul 2>&1 || (echo GCC not found. & pause & exit /b 1)
set CGO_ENABLED=1
echo [1/5] Downloading WebView2 loader
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup-webview2.ps1"
if errorlevel 1 goto fail
echo [2/5] Preparing local WebView2 control bridge
go run tools/patchwebview.go
if errorlevel 1 goto fail
echo [3/5] Downloading Go modules
go mod tidy -v
if errorlevel 1 goto fail
echo [4/5] Running core tests
go test -v -timeout=30s core.go twitch.go player.go metadata.go watch.go core_test.go metadata_test.go watch_test.go overlay.go overlay_frames.go overlay_frames_test.go wgc.go wgc_windows.go wgc_test.go
if errorlevel 1 goto fail
echo [5/5] Compiling GUI - first build may take a while
go build -v -o TwitchMusicBot.exe .
if errorlevel 1 goto fail
echo Built: %~dp0TwitchMusicBot.exe
pause
exit /b 0
:fail
echo Build failed. Copy the errors above.
pause
exit /b 1
