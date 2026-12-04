package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"testing"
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
