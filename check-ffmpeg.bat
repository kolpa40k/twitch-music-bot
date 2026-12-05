@echo off
setlocal
cd /d "%~dp0"
set "FF=ffmpeg.exe"
if defined TMB_FFMPEG set "FF=%TMB_FFMPEG%"
"%FF%" -hide_banner -filters 2>nul | findstr /i /c:"gfxcapture" >nul
if errorlevel 1 (
 echo ERROR: FFmpeg with gfxcapture is required.
 echo Download a recent Windows x64 static build from https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases
 echo Copy bin\ffmpeg.exe next to TwitchMusicBot.exe, then run this check again.
 pause
 exit /b 1
)
"%FF%" -hide_banner -h filter=gfxcapture 2>nul | findstr /i /c:"crop_left" >nul
if errorlevel 1 (
 echo ERROR: This gfxcapture build does not expose crop options. Update FFmpeg.
 pause
 exit /b 1
)
echo OK: Windows Graphics Capture and crop options available.
pause
