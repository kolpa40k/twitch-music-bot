package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Coordinates in physical pixels, relative to the verified window's client area.
type captureGeometry struct {
	HWND                                       uintptr
	ClientW, ClientH, Left, Top, Right, Bottom int
}

func makeGeometry(hwnd uintptr, cw, ch, x, y, w, h int, r frameRect) (captureGeometry, error) {
	for _, v := range []float64{r.X, r.Y, r.W, r.H} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return captureGeometry{}, errors.New("invalid video rectangle")
		}
	}
	if hwnd == 0 || cw < 1 || ch < 1 || w < 1 || h < 1 || x < 0 || y < 0 || x+w > cw || y+h > ch || r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > 1.00001 || r.Y+r.H > 1.00001 {
		return captureGeometry{}, errors.New("video outside window")
	}
	// Crop inward rather than expose neighboring UI pixels.
	l := x + int(math.Ceil(r.X*float64(w))) + 2
	t := y + int(math.Ceil(r.Y*float64(h))) + 2
	right := x + int(math.Floor((r.X+r.W)*float64(w))) - 2
	bottom := y + int(math.Floor((r.Y+r.H)*float64(h))) - 2
	if right-l < 64 || bottom-t < 64 || right > cw || bottom > ch {
		return captureGeometry{}, errors.New("video rectangle too small")
	}
	return captureGeometry{hwnd, cw, ch, l, t, cw - right, ch - bottom}, nil
}
func captureFPS() int {
	n, e := strconv.Atoi(os.Getenv("TMB_OVERLAY_FPS"))
	if e != nil || n < 15 || n > 60 {
		return 60
	}
	return n
}
func ffmpegPath() (string, error) {
	if v := os.Getenv("TMB_FFMPEG"); v != "" {
		return exec.LookPath(v)
	}
	if exe, e := os.Executable(); e == nil {
		p := filepath.Join(filepath.Dir(exe), "ffmpeg.exe")
		if f, e := os.Stat(p); e == nil && !f.IsDir() {
			return p, nil
		}
	}
	return exec.LookPath("ffmpeg")
}
func captureArgs(g captureGeometry, fps int) []string {
	// gfxcapture crops and scales on D3D11. Download only the small cropped image.
	filter := fmt.Sprintf("gfxcapture=hwnd=%d:monitor_idx=window:capture_border=0:capture_cursor=0:max_framerate=%d:crop_left=%d:crop_top=%d:crop_right=%d:crop_bottom=%d:width=640:height=360:resize_mode=scale_aspect,hwdownload,format=bgra", g.HWND, fps, g.Left, g.Top, g.Right, g.Bottom)
	return []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-filter_threads", "1", "-f", "lavfi", "-i", filter, "-an", "-fps_mode", "passthrough", "-c:v", "mjpeg", "-q:v", "5", "-threads", "2", "-f", "image2pipe", "-flush_packets", "1", "pipe:1"}
}

// FFmpeg emits independent JPEG images without embedded thumbnails. Keep only a
// bounded single image; a corrupt or oversize stream is rejected, not buffered.
func readJPEGs(r io.Reader, emit func([]byte)) error {
	br := bufio.NewReaderSize(r, 64*1024)
	const limit = 2 * 1024 * 1024
	var frame []byte
	var prev byte
	for {
		b, e := br.ReadByte()
		if e != nil {
			return e
		}
		if frame == nil {
			if prev == 0xff && b == 0xd8 {
				frame = make([]byte, 0, 64*1024)
				frame = append(frame, 0xff, 0xd8)
			}
		} else {
			frame = append(frame, b)
			if len(frame) > limit {
				return errors.New("oversize capture frame")
			}
			if prev == 0xff && b == 0xd9 {
				emit(frame)
				frame = nil
			}
		}
		prev = b
	}
}

type captureKey struct {
	Geometry captureGeometry
	ID       string
	Revision uint64
}
type captureRun struct {
	key        captureKey
	cancel     context.CancelFunc
	last       time.Time
	started    time.Time
	authorized time.Time
}
type wgcCapture struct {
	mu     sync.Mutex
	run    *captureRun
	retry  time.Time
	status string
}

var desktopCapture wgcCapture

func (c *wgcCapture) info() string { c.mu.Lock(); defer c.mu.Unlock(); return c.status }
func (c *wgcCapture) stopLocked() {
	if c.run != nil {
		c.run.cancel()
		c.run = nil
	}
	overlayFrames.clear()
}
func (c *wgcCapture) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
	c.status = "Capture idle"
}
func (c *wgcCapture) update(parent context.Context, key captureKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.run != nil && c.run.key == key {
		r := c.run
		r.authorized = now
		if now.Sub(r.started) < 8*time.Second || now.Sub(r.last) < 3*time.Second {
			return
		}
		c.stopLocked()
		c.status = "Capture stalled; restarting"
		c.retry = now.Add(time.Second)
	}
	if c.run != nil {
		c.stopLocked()
		c.retry = time.Time{}
	}
	if now.Before(c.retry) {
		return
	}
	path, e := ffmpegPath()
	if e != nil {
		c.status = "ffmpeg.exe not found"
		c.retry = now.Add(5 * time.Second)
		return
	}
	ctx, cancel := context.WithCancel(parent)
	r := &captureRun{key: key, cancel: cancel, started: now, authorized: now}
	c.run = r
	c.status = "Starting Windows Graphics Capture"
	go c.work(ctx, r, path)
}
func (c *wgcCapture) work(ctx context.Context, r *captureRun, path string) {
	cmd := exec.CommandContext(ctx, path, captureArgs(r.key.Geometry, captureFPS())...)
	hideCaptureConsole(cmd)
	pipe, e := cmd.StdoutPipe()
	if e == nil {
		cmd.Stderr = os.Stderr
		e = cmd.Start()
	}
	if e == nil {
		e = readJPEGs(pipe, func(b []byte) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.run != r || ctx.Err() != nil {
				return
			}
			now := time.Now()
			r.last = now
			if now.Sub(r.authorized) > 600*time.Millisecond {
				return
			}
			c.status = "WGC active"
			overlayFrames.put(r.key.ID, r.key.Revision, b)
		})
		r.cancel()
		_ = cmd.Wait()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run == r {
		c.stopLocked()
		c.retry = time.Now().Add(3 * time.Second)
		c.status = "WGC stopped; check console / FFmpeg"
		if e != nil {
			log.Printf("WGC: %v", e)
		}
	}
}
