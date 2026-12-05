package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"math"
	"sync"
	"time"
)

type frameRect struct{ X, Y, W, H float64 }
type frameCache struct {
	mu      sync.RWMutex
	id      string
	rev     uint64
	data    []byte
	at      time.Time
	demand  time.Time
	seq     uint64
	changed chan struct{}
}

var overlayFrames frameCache

func (f *frameCache) requested() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return time.Since(f.demand) < 4*time.Second
}
func (f *frameCache) get(id string, rev uint64) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.demand = time.Now()
	if f.id != id || f.rev != rev || time.Since(f.at) > 2*time.Second {
		return nil
	}
	return f.data
}
func (f *frameCache) put(id string, rev uint64, b []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.id = id
	f.rev = rev
	f.data = b
	f.at = time.Now()
	f.notifyLocked()
}
func (f *frameCache) notifyLocked() {
	f.seq++
	if f.changed != nil {
		close(f.changed)
	}
	f.changed = make(chan struct{})
}
func (f *frameCache) clear() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data != nil {
		f.data = nil
		f.notifyLocked()
	}
}

// Wait for a new frame, never enqueue frames for a slow consumer.
func (f *frameCache) next(ctx context.Context, id string, rev, after uint64) ([]byte, uint64) {
	for {
		f.mu.Lock()
		f.demand = time.Now()
		if f.id == id && f.rev == rev && f.seq > after && len(f.data) > 0 && time.Since(f.at) < time.Second {
			b, seq := f.data, f.seq
			f.mu.Unlock()
			return b, seq
		}
		if f.changed == nil {
			f.changed = make(chan struct{})
		}
		ch := f.changed
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, 0
		case <-ch:
		}
	}
}
func cropFrame(b []byte, r frameRect) []byte {
	for _, v := range []float64{r.X, r.Y, r.W, r.H} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
	}
	if r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > 1.00001 || r.Y+r.H > 1.00001 {
		return nil
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width < 1 || cfg.Height < 1 {
		return nil
	}
	im, e := jpeg.Decode(bytes.NewReader(b))
	if e != nil {
		return nil
	}
	bounds := im.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	rect := image.Rect(int(math.Ceil(r.X*w)), int(math.Ceil(r.Y*h)), int(math.Floor((r.X+r.W)*w)), int(math.Floor((r.Y+r.H)*h))).Intersect(bounds)
	if rect.Dx() < 32 || rect.Dy() < 32 {
		return nil
	}
	sub, ok := im.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil
	}
	var out bytes.Buffer
	if jpeg.Encode(&out, sub.SubImage(rect), &jpeg.Options{Quality: 78}) != nil {
		return nil
	}
	return out.Bytes()
}
func frameScript(video string) string {
	b, _ := json.Marshal(video)
	return `(function(id){if(location.origin!=='https://www.youtube.com'||location.pathname!=='/watch'||new URL(location.href).searchParams.get('v')!==id)return null;const p=document.getElementById('movie_player'),v=p&&p.querySelector('video.html5-main-video');if(!v||v.readyState<2||p.classList.contains('ad-showing')||p.classList.contains('ad-interrupting'))return null;try{if(p.getVideoData().video_id!==id)return null}catch(e){return null}const r=v.getBoundingClientRect(),w=innerWidth,h=innerHeight;if(!w||!h||r.left<0||r.top<0||r.right>w+.01||r.bottom>h+.01||r.width<32||r.height<32)return null;const el=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2);if(!el||!p.contains(el))return null;return {X:r.left/w,Y:r.top/h,W:r.width/w,H:r.height/h};})(` + string(b) + `)`
}
