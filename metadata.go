package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type VideoMeta struct {
	Title     string
	Thumbnail []byte
}
type metaEntry struct {
	data VideoMeta
	next time.Time
}
type Metadata struct {
	mu      sync.Mutex
	entries map[string]metaEntry
	proxy   string
}

func newMetadata() *Metadata { return &Metadata{entries: make(map[string]metaEntry)} }
func (m *Metadata) get(id string) VideoMeta {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[id].data
}
func (m *Metadata) setProxy(proxy string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proxy != proxy {
		m.proxy = proxy
		m.entries = make(map[string]metaEntry)
	}
}
func (m *Metadata) run(ctx context.Context, s *Store) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		m.mu.Lock()
		proxy := m.proxy
		m.mu.Unlock()
		if proxy == "" {
			continue
		}
		u, e := proxyAddress(proxy)
		if e != nil {
			continue
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyURL(u)
		client := &http.Client{Transport: tr, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		n := s.snapshot()
		tracks := n.Queue
		if n.Current != nil {
			tracks = append([]Track{*n.Current}, tracks...)
		}
		for _, t := range tracks {
			if ctx.Err() != nil {
				break
			}
			if !videoID.MatchString(t.Video) {
				continue
			}
			m.mu.Lock()
			entry := m.entries[t.Video]
			same := m.proxy == proxy
			m.mu.Unlock()
			if !same {
				break
			}
			if time.Now().Before(entry.next) {
				continue
			}
			data, e := fetchMetadata(ctx, client, t.Video)
			delay := time.Minute
			if e == nil {
				delay = 24 * time.Hour
			} else if entry.data.Title != "" {
				data = entry.data
			}
			m.mu.Lock()
			if m.proxy == proxy {
				if len(m.entries) >= 256 {
					for k := range m.entries {
						delete(m.entries, k)
						break
					}
				}
				m.entries[t.Video] = metaEntry{data, time.Now().Add(delay)}
			}
			m.mu.Unlock()
		}
		tr.CloseIdleConnections()
	}
}
func fetchMetadata(ctx context.Context, c *http.Client, id string) (VideoMeta, error) {
	if !videoID.MatchString(id) {
		return VideoMeta{}, fmt.Errorf("invalid video ID")
	}
	watch := "https://www.youtube.com/watch?v=" + id
	endpoint := "https://www.youtube.com/oembed?format=json&url=" + url.QueryEscape(watch)
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if e != nil {
		return VideoMeta{}, e
	}
	resp, e := c.Do(req)
	if e != nil {
		return VideoMeta{}, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return VideoMeta{}, fmt.Errorf("oEmbed HTTP %d", resp.StatusCode)
	}
	var v struct {
		Title string `json:"title"`
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&v); e != nil {
		return VideoMeta{}, e
	}
	if v.Title == "" {
		return VideoMeta{}, fmt.Errorf("no title")
	}
	result := VideoMeta{Title: v.Title}
	req, e = http.NewRequestWithContext(ctx, "GET", "https://i.ytimg.com/vi/"+id+"/hqdefault.jpg", nil)
	if e != nil {
		return result, e
	}
	img, e := c.Do(req)
	if e != nil {
		return result, e
	}
	defer img.Body.Close()
	if img.StatusCode != 200 {
		return result, fmt.Errorf("thumbnail HTTP %d", img.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(img.Body, (512<<10)+1))
	if e != nil {
		return result, e
	}
	if len(b) > 512<<10 || len(b) < 3 || b[0] != 0xff || b[1] != 0xd8 {
		return result, fmt.Errorf("invalid thumbnail")
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1920 || cfg.Height > 1080 {
		return result, fmt.Errorf("invalid thumbnail dimensions")
	}
	result.Thumbnail = b
	return result, nil
}
