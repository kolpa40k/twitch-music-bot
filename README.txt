Twitch Music Bot v0.9.1 — latency patch for working v0.9
Close the bot and keep a copy of your working v0.9 folder and Portable EXE.
Replace stream.go, stream_test.go, overlay.html and build.bat in your existing v0.9 source folder.
Run build.bat. Transfer only TwitchMusicBot-Portable.exe to the streaming PC.
Keep existing FFmpeg and WebView2Loader.dll on the build PC. No driver changes required.
Refresh Browser Source cache. Existing URL and dimensions unchanged.
Changes: 50 ms MP4 fragment target instead of 100 ms; browser catches up at 1.05x if buffered lead exceeds 230 ms, seeks to 150 ms behind live edge if lead exceeds 450 ms or playback falls outside buffered range. Video only; audio source unchanged. Existing x264 zerolatency and 30 fps fallback unchanged.
Tests: Go core with race detector, JS syntax and four buffer policy cases, synthetic H.264/MP4 encode. Actual Windows capture and Streamlabs latency not measured.
If playback stutters, restore the previous Portable EXE. Window title remains v0.9 to preserve capture matching.
