@echo off
setlocal
cd /d "%~dp0"
where go >nul 2>&1 || (echo Go not found. & pause & exit /b 1)
where gcc >nul 2>&1 || (echo GCC not found. & pause & exit /b 1)
set CGO_ENABLED=1
echo [1/7] Downloading WebView2 loader
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup-webview2.ps1"
if errorlevel 1 goto fail
echo [2/7] Preparing local WebView2 control bridge
go run tools/patchwebview.go
if errorlevel 1 goto fail
echo [3/7] Preparing application icon resource
set WINDRES=
where windres >nul 2>&1 && set WINDRES=windres
if not defined WINDRES (
  where x86_64-w64-mingw32-windres >nul 2>&1 && set WINDRES=x86_64-w64-mingw32-windres
)
if defined WINDRES (
  %WINDRES% -i appicon.rc -O coff -o appicon.syso
  if errorlevel 1 goto fail
) else (
  echo windres not found, skipping EXE icon resource. Window and taskbar icon will still use appicon.png.
  if exist appicon.syso del /f /q appicon.syso >nul 2>&1
)
echo [4/7] Downloading Go modules
go mod tidy -v
if errorlevel 1 goto fail
echo [5/7] Running core tests
go test -v -timeout=30s core.go twitch.go player.go metadata.go watch.go core_test.go metadata_test.go watch_test.go overlay.go overlay_frames.go overlay_frames_test.go wgc.go stream.go wgc_windows.go wgc_test.go stream_test.go
if errorlevel 1 goto fail
echo [6/7] Compiling GUI - first build may take a while
go build -v -ldflags "-H=windowsgui" -o TwitchMusicBot.exe main.go core.go twitch.go player.go metadata.go watch.go overlay.go overlay_frames.go wgc.go stream.go wgc_windows.go
if errorlevel 1 goto fail
echo [7/7] Packing portable EXE
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0pack-auto.ps1"
if errorlevel 1 goto fail
echo Built: %~dp0TwitchMusicBot-Portable.exe
pause
exit /b 0
:fail
echo Build failed. Copy the errors above.
pause
exit /b 1
