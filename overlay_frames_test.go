package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"math"
	"testing"
	"time"
)

func TestOverlayCrop(t *testing.T) {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 400, 200)), nil)
	out := cropFrame(b.Bytes(), frameRect{.25, .25, .5, .5})
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(out))
	if e != nil || cfg.Width != 200 || cfg.Height != 100 {
		t.Fatalf("crop %v %v", cfg, e)
	}
	for _, r := range []frameRect{{-.1, 0, 1, 1}, {0, 0, 2, 1}, {0, 0, math.NaN(), 1}} {
		if cropFrame(b.Bytes(), r) != nil {
			t.Fatal("invalid crop accepted")
		}
	}
}
func TestOverlayCache(t *testing.T) {
	var f frameCache
	f.put("a", 2, []byte{1})
	if len(f.get("a", 2)) != 1 || f.get("b", 2) != nil || f.get("a", 3) != nil || !f.requested() {
		t.Fatal("cache identity")
	}
	f.clear()
	if f.get("a", 2) != nil {
		t.Fatal("clear")
	}
}

func TestOverlayLatestOnly(t *testing.T) {
	var f frameCache
	f.put("a", 1, []byte{1})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, seq := f.next(ctx, "a", 1, 0)
	f.put("a", 1, []byte{2})
	f.put("a", 1, []byte{3})
	b, next := f.next(ctx, "a", 1, seq)
	if len(b) != 1 || b[0] != 3 || next <= seq {
		t.Fatal("old frame queued")
	}
	short, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if b, _ := f.next(short, "a", 1, next); b != nil {
		t.Fatal("duplicate frame")
	}
}
func TestOverlayWake(t *testing.T) {
	var f frameCache
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { time.Sleep(10 * time.Millisecond); f.put("a", 1, []byte{4}) }()
	b, _ := f.next(ctx, "a", 1, 0)
	if len(b) != 1 || b[0] != 4 {
		t.Fatal("missed notification")
	}
}
