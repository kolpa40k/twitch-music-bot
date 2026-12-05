package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStreamArguments(t *testing.T) {
	g := captureGeometry{HWND: 42, Left: 10, Top: 20, Right: 30, Bottom: 40}
	a := strings.Join(streamArgs(g, encoder{"libx264", 30}), " ")
	for _, v := range []string{"hwnd=42:", "crop_left=10", "fps=30", "libx264", "zerolatency", "-bf 0", "-frag_duration 50000", "empty_moov", "-f mp4 pipe:1"} {
		if !strings.Contains(a, v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"monitor_idx", "mjpeg", "image2pipe"} {
		if strings.Contains(a, v) {
			t.Fatal(v)
		}
	}
}
func TestCaptureAuthorization(t *testing.T) {
	var c wgcCapture
	k := captureKey{ID: "x", Revision: 1}
	c.update(context.Background(), k)
	if !c.valid(k) {
		t.Fatal("not valid")
	}
	c.mu.Lock()
	c.authorized = time.Now().Add(-2 * time.Second)
	c.mu.Unlock()
	if c.valid(k) {
		t.Fatal("stale")
	}
	c.update(context.Background(), k)
	c.stop()
	if c.valid(k) {
		t.Fatal("stopped")
	}
}
