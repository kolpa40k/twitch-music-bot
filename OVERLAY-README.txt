Twitch Music Bot — Single Browser Overlay v0.6 (experimental)

1. Close the previous bot. Extract the complete project into a new folder.
2. Copy WebView2Loader.dll from the working v0.4/v0.5 into this folder.
3. Run build.bat (required: patches the local WebView module), then TwitchMusicBot.exe.
4. Keep Happ connected and start a track. Keep the video fully visible inside the bot; do not minimize the bot or scroll the video out of view.
5. Streamlabs: Sources > + > Browser Source. URL http://127.0.0.1:8765/overlay ; width 960, height 630, FPS 30; Local file OFF.
6. Remove old overlay window capture and mask, keep existing Application Audio Capture for bot audio. Monitor Off. No audio is carried by the browser overlay.

The bot captures its existing WebView using CapturePreview, validates the YouTube video and visible rectangle before/after capture, crops in memory and serves only JPEG frames to loopback. It does not start a second YouTube player. Approximate maximum 10 frame requests/sec, actual FPS depends on WebView and machine. Cover fallback if frames unavailable. No capture of protected/black video is guaranteed. Existing UI and playback logic remain as before. Cost is current reward cost, not historical cost. Only use content you have rights to broadcast.
Core/crop/cache tests and JS syntax verified on Linux; native Windows bridge, real video capture and Streamlabs not verified. If build fails, copy the error; if cover only, check full video visible, reload browser source, and check console. The older cover-only URL is /overlay?mode=cover.
