Twitch Music Bot v0.8 — Windows Graphics Capture overlay (experimental)

Setup (Windows 10/11 x64, WebView2, Go/GCC as for v0.7):
1. Close v0.7. Extract this archive to a NEW folder. Copy WebView2Loader.dll.
2. Get a recent Windows x64 static FFmpeg build:
   https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases
   Choose ffmpeg-master-latest-win64-gpl.zip. Extract bin/ffmpeg.exe and place
   it next to build.bat / TwitchMusicBot.exe. Run check-ffmpeg.bat.
   The build must contain gfxcapture with crop options (FFmpeg 8.1+ or recent master).
3. Run build.bat, then TwitchMusicBot.exe. Existing app data and profile remain.
4. Start Happ and the bot's player; play a track. Keep the bot window unminimized,
   the video completely in view. Don't resize or open account/settings dialogs
   while the video is being captured on stream. Hide the overlay before doing so.
5. Streamlabs: keep ONE Browser Source at http://127.0.0.1:8765/overlay
   960 x 630, custom FPS 60. Refresh cache of current page. Enable shutdown source
   when not visible if you want capture to stop off-scene. Keep existing audio source.
6. Debug: http://127.0.0.1:8765/overlay?debug=1 (actual delivered FPS + WGC status).
   Remove debug=1 after checking. Cover-only mode: ?mode=cover (no capture).

No CapturePreview/JPEG crop in the GUI path: FFmpeg uses Windows Graphics Capture,
D3D11 crop/scale, then one JPEG encode (640x360) and sends frames over a pipe.
Go serves only the latest frame using the existing long-poll endpoint; there is
no Go decode/re-encode, and no second YouTube player. The target is up to 60 FPS;
the source video's frame rate and Windows/GPU/CPU determine actual delivery.
If the bot can't find FFmpeg or capture fails, it shows the cover and logs errors.
Capture is only started while the browser source requests video. The process
is stopped on track navigation, closing the bot, or invalid video geometry.
The overlay font remains Caveat via Google Fonts.

Optional: set TMB_OVERLAY_FPS=30 in PowerShell before running the EXE if CPU usage
is high. Set TMB_FFMPEG to the full path of another compatible ffmpeg.exe.
Audio stays on existing Application Audio Capture. This version reduces video
capture delay but does not timestamp or mux audio; exact A/V sync is not guaranteed.
Use a short local recording to check real sync before adjusting an audio offset.

Verification: portable core tests, race detector, Windows cross-compile of core
and JavaScript syntax checked. Native WGC/FFmpeg and GUI not tested on Windows.
If the crop is incorrect or shows the wrong area, hide source immediately and
send a screenshot of the bot layout and debug status. No desktop capture fallback.
