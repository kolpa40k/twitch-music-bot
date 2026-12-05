Twitch Music Bot v0.7 — low latency overlay

1. Close the old bot. Extract this full source archive to a new directory.
2. Copy WebView2Loader.dll from your old installation, then run build.bat.
3. Run TwitchMusicBot.exe; keep the player window visible and video fully in view.
4. Streamlabs Browser Source: http://127.0.0.1:8765/overlay , 960 x 630, 60 FPS.
   Refresh cache. Keep the existing separate audio capture. No extra visual source.
5. For actual delivered frame rate use http://127.0.0.1:8765/overlay?debug=1 .
   Remove ?debug=1 after testing.

Capture target: 30 attempts/sec, one capture pipeline in flight. The browser
waits for new frames, never requests an old frame twice, and skips intermediate
frames if it falls behind. JPEG crop runs off the GUI thread. Actual FPS depends
on WebView2 CapturePreview, video size and CPU; 30 FPS is not guaranteed.
Caveat is loaded via Google Fonts as in the previous font patch.
Settings/queue/profile use existing app data. Native Windows capture untested.
