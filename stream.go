package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

type wgcCapture struct {
	mu         sync.Mutex
	key        captureKey
	authorized time.Time
	status     string
	cancel     context.CancelFunc
	serial     uint64
	busy       bool
}

var desktopCapture wgcCapture

func (c *wgcCapture) info() string { c.mu.Lock(); defer c.mu.Unlock(); return c.status }
func (c *wgcCapture) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.key = captureKey{}
	c.authorized = time.Time{}
	c.status = "Capture idle"
}
func (c *wgcCapture) update(_ context.Context, k captureKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key != k {
		if c.cancel != nil {
			c.cancel()
		}
		c.key = k
		c.status = "Window verified"
	}
	c.authorized = time.Now()
}
func (c *wgcCapture) valid(k captureKey) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.key == k && time.Since(c.authorized) < time.Second
}
func (c *wgcCapture) setStatus(s string) { c.mu.Lock(); defer c.mu.Unlock(); c.status = s }

type encoder struct {
	name string
	fps  int
}

func encoderArgs(e encoder) []string {
	a := []string{"-c:v", e.name, "-pix_fmt", "yuv420p", "-profile:v", "baseline", "-g", fmt.Sprint(e.fps / 2), "-bf", "0", "-b:v", "1800k", "-maxrate", "2400k", "-bufsize", "600k"}
	switch e.name {
	case "h264_nvenc":
		a = append(a, "-preset", "p3", "-tune", "ull", "-rc-lookahead", "0", "-zerolatency", "1")
	case "libx264":
		a = append(a, "-preset", "ultrafast", "-tune", "zerolatency", "-threads", "4")
	case "h264_amf":
		a = append(a, "-usage", "ultralowlatency")
	case "h264_qsv":
		a = append(a, "-preset", "veryfast", "-look_ahead", "0")
	}
	return a
}

var encMu sync.Mutex
var encCached encoder

func chooseEncoder(ctx context.Context, path string) (encoder, error) {
	encMu.Lock()
	defer encMu.Unlock()
	if encCached.name != "" {
		return encCached, nil
	}
	for _, name := range []string{"h264_nvenc", "h264_amf", "h264_qsv", "libx264"} {
		fps := captureFPS()
		if name == "libx264" && fps > 30 {
			fps = 30
		}
		e := encoder{name, fps}
		p, cancel := context.WithTimeout(ctx, 5*time.Second)
		a := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=640x360:rate=%d", fps), "-frames:v", "12"}
		a = append(a, encoderArgs(e)...)
		a = append(a, "-f", "null", "-")
		cmd := exec.CommandContext(p, path, a...)
		hideCaptureConsole(cmd)
		err := cmd.Run()
		cancel()
		if err == nil {
			encCached = e
			return e, nil
		}
		if ctx.Err() != nil {
			return encoder{}, ctx.Err()
		}
	}
	return encoder{}, fmt.Errorf("no working H.264 encoder")
}
func streamArgs(g captureGeometry, e encoder) []string {
	filter := fmt.Sprintf("gfxcapture=hwnd=%d:capture_border=0:capture_cursor=0:max_framerate=%d:crop_left=%d:crop_top=%d:crop_right=%d:crop_bottom=%d:width=640:height=360:resize_mode=scale_aspect,hwdownload,format=bgra,fps=%d,format=yuv420p", g.HWND, e.fps, g.Left, g.Top, g.Right, g.Bottom, e.fps)
	a := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-filter_threads", "2", "-f", "lavfi", "-i", filter, "-an"}
	a = append(a, encoderArgs(e)...)
	return append(a, "-movflags", "+empty_moov+default_base_moof+frag_keyframe", "-frag_duration", "100000", "-flush_packets", "1", "-f", "mp4", "pipe:1")
}
func demand() { overlayFrames.mu.Lock(); overlayFrames.demand = time.Now(); overlayFrames.mu.Unlock() }
func (c *wgcCapture) serve(w http.ResponseWriter, r *http.Request, s *Store) {
	id := r.URL.Query().Get("id")
	n := s.snapshot()
	if n.Current == nil || n.Current.ID != id {
		http.NotFound(w, r)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(35 * time.Second))
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	demand()
	// Only one capture process. A stale browser connection cannot spawn more.
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		http.Error(w, "capture busy", 503)
		return
	}
	c.busy = true
	c.serial++
	ticket := c.serial
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.serial == ticket {
			c.busy = false
			c.cancel = nil
		}
		c.mu.Unlock()
	}()
	path, err := ffmpegPath()
	if err != nil {
		c.setStatus("ffmpeg.exe not found")
		http.Error(w, "ffmpeg missing", 503)
		return
	}
	c.setStatus("Checking encoder")
	// Keep geometry polling active while probing, but do not expose any video yet.
	heartbeat := time.NewTicker(200 * time.Millisecond)
	defer heartbeat.Stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-heartbeat.C:
				demand()
			}
		}
	}()
	e, err := chooseEncoder(ctx, path)
	if err != nil {
		c.setStatus(err.Error())
		http.Error(w, "encoder unavailable", 503)
		return
	}
	var k captureKey
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) {
		c.mu.Lock()
		k = c.key
		ok := k.ID == id && k.Revision == n.Revision && time.Since(c.authorized) < time.Second
		if ok {
			c.cancel = cancel
		}
		c.mu.Unlock()
		if ok {
			break
		}
		k = captureKey{}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	if k.ID == "" {
		http.Error(w, "video rectangle unavailable", 503)
		return
	}
	cmd := exec.CommandContext(ctx, path, streamArgs(k.Geometry, e)...)
	hideCaptureConsole(cmd)
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		c.setStatus(err.Error())
		http.Error(w, "capture start failed", 503)
		return
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	// Kill the process if the window/track authorization expires, even if stdout stalls.
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !c.valid(k) {
					cancel()
					return
				}
			}
		}
	}()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	b := make([]byte, 32*1024)
	sent := false
	for {
		nr, er := pipe.Read(b)
		if nr > 0 {
			latest := s.snapshot()
			if ctx.Err() != nil || !c.valid(k) || latest.Current == nil || latest.Current.ID != id || latest.Revision != k.Revision {
				return
			}
			_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if _, err = w.Write(b[:nr]); err != nil {
				return
			}
			if err = rc.Flush(); err != nil {
				return
			}
			if !sent {
				c.setStatus(fmt.Sprintf("WGC / %s / %d fps target", e.name, e.fps))
				sent = true
			}
		}
		if er != nil {
			if ctx.Err() == nil {
				c.setStatus("Capture ended: " + e.name)
				if !sent {
					encMu.Lock()
					if e.name != "libx264" {
						encCached = encoder{"libx264", 30}
					}
					encMu.Unlock()
				}
			}
			if !sent && er == io.EOF {
				http.Error(w, "capture produced no video", 503)
			}
			return
		}
	}
}
