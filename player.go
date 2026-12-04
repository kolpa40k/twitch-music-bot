package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed player.html
var playerHTML string

type Player struct {
	store     *Store
	mu        sync.Mutex
	last      time.Time
	message   string
	address   string
	server    *http.Server
	info      PlayerInfo
	started   time.Time
	failure   PlayerFailure
	watchMode bool
}

func startPlayer(s *Store) (*Player, error) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	p := &Player{store: s}
	base := "/" + randomID() + "/"
	p.address = "http://" + l.Addr().String() + base
	m := http.NewServeMux()
	m.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != base || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, playerHTML)
	})
	m.HandleFunc(base+"state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		p.mu.Lock()
		p.last = time.Now()
		p.mu.Unlock()
		n := s.snapshot()
		id := ""
		if n.Current != nil {
			id = n.Current.Video
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(struct {
			Video    string
			Revision uint64
			Paused   bool
			Volume   int
		}{id, n.Revision, n.Paused, n.Volume})
	})
	m.HandleFunc(base+"event", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(405)
			return
		}
		var v struct {
			Revision             uint64
			Kind, Message, Title string
			Position, Duration   float64
			Code                 int
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&v); e != nil {
			http.Error(w, "bad event", 400)
			return
		}
		p.mu.Lock()
		watching := p.watchMode
		p.mu.Unlock()
		if watching || v.Revision != s.snapshot().Revision {
			w.WriteHeader(204)
			return
		}
		switch v.Kind {
		case "ended":
			if e := s.finish(v.Revision, "FULFILLED"); e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
		case "error", "playing", "ready", "blocked", "paused", "loading":
			p.mu.Lock()
			p.message = v.Message
			if v.Kind == "error" && v.Code != 0 {
				p.failure = PlayerFailure{v.Revision, v.Code, v.Message}
			}
			if v.Kind == "playing" && p.failure.Revision == v.Revision {
				p.failure = PlayerFailure{}
			}
			p.mu.Unlock()
		case "progress":
			if v.Position >= 0 && v.Duration >= 0 {
				p.mu.Lock()
				p.info = PlayerInfo{v.Revision, v.Title, v.Position, v.Duration}
				p.mu.Unlock()
			}
		}
		w.WriteHeader(204)
	})
	p.server = &http.Server{Handler: m, ReadHeaderTimeout: 5 * time.Second}
	go p.server.Serve(l)
	return p, nil
}

// PlayerInfo is live telemetry, not the persistent queue.
type PlayerFailure struct {
	Revision uint64
	Code     int
	Message  string
}

func (p *Player) failed() PlayerFailure { p.mu.Lock(); defer p.mu.Unlock(); return p.failure }
func (p *Player) enterWatch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.watchMode = true
	p.failure = PlayerFailure{}
}
func (p *Player) clearFailure() { p.mu.Lock(); defer p.mu.Unlock(); p.failure = PlayerFailure{} }
func watchURL(id string) (*url.URL, error) {
	if !videoID.MatchString(id) {
		return nil, errors.New("Некорректное видео")
	}
	return url.Parse("https://www.youtube.com/watch?v=" + id)
}
func failureAction(code int) string {
	switch code {
	case 101, 150:
		return "watch"
	case 2, 100:
		return "refund"
	default:
		return "retry"
	}
}

type PlayerInfo struct {
	Revision           uint64
	Title              string
	Position, Duration float64
}

func (p *Player) status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.last) > 5*time.Second {
		if !p.started.IsZero() {
			if time.Since(p.started) < 20*time.Second {
				return "WebView2: загрузка…"
			}
			return "Нет связи с WebView2. Проверь Runtime / журнал и нажми перезагрузить."
		}
		return "Плеер не запущен"
	}
	if p.message == "" {
		return "WebView2: страница открыта, ожидаем YouTube…"
	}
	return p.message
}
func (p *Player) telemetry() PlayerInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.info
}
func (p *Player) starting() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started = time.Now()
	p.watchMode = false
	p.last = time.Time{}
	p.message = ""
	p.info = PlayerInfo{}
	p.failure = PlayerFailure{}
}
func proxyAddress(proxy string) (*url.URL, error) {
	u, e := url.Parse(proxy)
	if e != nil || u == nil || u.Hostname() == "" || u.Port() == "" || u.User != nil || (u.Scheme != "socks5" && u.Scheme != "http" && u.Scheme != "https") || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(proxy, ";, \\\"\r\n\t") {
		return nil, errors.New("Прокси: socks5://127.0.0.1:10808 (без логина и пароля)")
	}
	return u, nil
}
func checkProxy(proxy string) error {
	u, e := proxyAddress(proxy)
	if e != nil {
		return e
	}
	c, e := net.DialTimeout("tcp", u.Host, 3*time.Second)
	if e != nil {
		return fmt.Errorf("Happ: прокси недоступен: %w", e)
	}
	return c.Close()
}

// These environment variables affect only this process and its WebView2 children.
func configureWebView(proxy, dir string) error {
	if _, e := proxyAddress(proxy); e != nil {
		return e
	}
	profile := filepath.Join(dir, "webview2-profile")
	if e := os.MkdirAll(profile, 0700); e != nil {
		return e
	}
	if e := os.Setenv("WEBVIEW2_USER_DATA_FOLDER", profile); e != nil {
		return e
	}
	return os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--proxy-server="+proxy+" --disable-quic --autoplay-policy=no-user-gesture-required --proxy-bypass-list=127.0.0.1;localhost")
}
func (p *Player) close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	p.server.Shutdown(ctx)
}
