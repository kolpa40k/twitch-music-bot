package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, e := openStore(filepath.Join(t.TempDir(), "queue.json"))
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestParseVideo(t *testing.T) {
	for _, u := range []string{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=12", "https://youtu.be/dQw4w9WgXcQ?si=test", "https://music.youtube.com/watch?v=dQw4w9WgXcQ", "https://youtube.com/shorts/dQw4w9WgXcQ"} {
		id, e := parseVideo(u)
		if e != nil || id != "dQw4w9WgXcQ" {
			t.Fatalf("%s: %s %v", u, id, e)
		}
	}
	for _, u := range []string{"https://youtube.com.evil.com/watch?v=dQw4w9WgXcQ", "https://youtube.com@evil.com/watch?v=dQw4w9WgXcQ", "https://youtube.com/playlist?list=x", "javascript:alert(1)", "https://youtu.be/abc"} {
		if _, e := parseVideo(u); e == nil {
			t.Fatalf("accepted %s", u)
		}
	}
}
func TestQueuePersistenceAndSettlement(t *testing.T) {
	s := testStore(t)
	a := Track{ID: "1", Video: "dQw4w9WgXcQ", Redemption: "r1"}
	b := Track{ID: "2", Video: "dQw4w9WgXcQ", Redemption: "r2"}
	must(t, s.add(a))
	must(t, s.add(a))
	must(t, s.add(b))
	must(t, s.move("2", -1))
	must(t, s.play())
	v := s.snapshot()
	if v.Current.ID != "2" || len(v.Queue) != 1 {
		t.Fatal(v)
	}
	must(t, s.finish(v.Revision, "FULFILLED"))
	must(t, s.finish(v.Revision, "FULFILLED"))
	if s.remove("missing") == nil {
		t.Fatal("missing track accepted")
	}
	v = s.snapshot()
	if v.Current.ID != "1" || len(v.Settlements) != 1 || v.Settlements[0].Status != "FULFILLED" {
		t.Fatal(v)
	}
	must(t, s.finish(v.Revision, "CANCELED"))
	must(t, s.add(Track{ID: "3", Video: "", Redemption: "bad"}))
	restored, e := openStore(s.path)
	must(t, e)
	v = restored.snapshot()
	if !v.Paused || v.Current != nil || len(v.Settlements) != 3 || v.Settlements[1].Status != "CANCELED" || v.Settlements[2].Status != "CANCELED" {
		t.Fatal(v)
	}
	must(t, restored.ack("r2"))
	if len(restored.snapshot().Settlements) != 2 {
		t.Fatal("ack failed")
	}
}
func TestConcurrentDuplicates(t *testing.T) {
	s := testStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.add(Track{ID: "same", Video: "dQw4w9WgXcQ", Redemption: "same"}); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if len(s.snapshot().Queue) != 1 {
		t.Fatal("duplicate")
	}
}
func TestWriteFailureDoesNotMutate(t *testing.T) {
	s := testStore(t)
	must(t, os.RemoveAll(filepath.Dir(s.path)))
	if s.add(Track{ID: "x", Video: "dQw4w9WgXcQ"}) == nil || len(s.snapshot().Queue) != 0 {
		t.Fatal("lost transaction")
	}
}
func TestPlayerHTTP(t *testing.T) {
	s := testStore(t)
	must(t, s.add(Track{ID: "1", Video: "dQw4w9WgXcQ", Redemption: "r"}))
	must(t, s.play())
	p, e := startPlayer(s)
	must(t, e)
	defer p.close()
	r, e := http.Get(p.address + "state")
	must(t, e)
	var state struct {
		Video    string
		Revision uint64
	}
	must(t, json.NewDecoder(r.Body).Decode(&state))
	r.Body.Close()
	if state.Video != "dQw4w9WgXcQ" {
		t.Fatal(state)
	}
	b, _ := json.Marshal(map[string]any{"kind": "ended", "revision": state.Revision})
	r, e = http.Post(p.address+"event", "application/json", strings.NewReader(string(b)))
	must(t, e)
	r.Body.Close()
	if r.StatusCode != 204 || s.snapshot().Current != nil || len(s.snapshot().Settlements) != 1 {
		t.Fatal("end not processed")
	}
}

type rewriteTransport struct{ dest string }

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := *req.URL
	u.Scheme = "http"
	u.Host = strings.TrimPrefix(r.dest, "http://")
	req = req.Clone(req.Context())
	req.URL = &u
	return http.DefaultTransport.RoundTrip(req)
}
func TestTwitchPollAndRefund(t *testing.T) {
	s := testStore(t)
	patches := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake" || r.Header.Get("Client-Id") != "client" {
			t.Error("headers")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "PATCH" {
			patches++
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "CANCELED") {
				t.Error(string(b))
			}
			io.WriteString(w, `{"data":[]}`)
			return
		}
		if r.URL.Query().Get("after") == "" {
			io.WriteString(w, `{"data":[{"id":"a","user_name":"one","user_input":"https://youtu.be/dQw4w9WgXcQ","redeemed_at":"2025-01-01T00:00:00Z"}],"pagination":{"cursor":"next"}}`)
		} else {
			io.WriteString(w, `{"data":[{"id":"b","user_name":"two","user_input":"wrong","redeemed_at":"2025-01-01T00:01:00Z"}],"pagination":{}}`)
		}
	}))
	defer server.Close()
	cfg := defaultConfig()
	cfg.ClientID = "client"
	tw := newTwitch(cfg, "", s, func(string) {}, func(string, string) {})
	tw.http.Transport = rewriteTransport{server.URL}
	tw.token.Access = "fake"
	tw.userID = "u"
	tw.reward = "reward"
	must(t, tw.poll(context.Background()))
	must(t, tw.poll(context.Background()))
	v := s.snapshot()
	if len(v.Queue) != 1 || len(v.Settlements) != 1 {
		t.Fatal(v)
	}
	must(t, tw.flush(context.Background()))
	if patches != 1 || len(s.snapshot().Settlements) != 0 {
		t.Fatal("refund failed")
	}
}

func TestProxySettings(t *testing.T) {
	for _, good := range []string{"socks5://127.0.0.1:10808", "http://127.0.0.1:10809"} {
		_, e := proxyAddress(good)
		must(t, e)
	}
	for _, bad := range []string{"", "socks5://127.0.0.1", "socks5://user:pw@127.0.0.1:10808", "http://127.0.0.1:80/path", "http://127.0.0.1:80;direct://", "http://127.0.0.1:80 --no-proxy-server"} {
		if _, e := proxyAddress(bad); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", "")
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	dir := t.TempDir()
	must(t, configureWebView("socks5://127.0.0.1:10808", dir))
	if os.Getenv("WEBVIEW2_USER_DATA_FOLDER") != filepath.Join(dir, "webview2-profile") || !strings.Contains(os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"), "--proxy-server=socks5://127.0.0.1:10808") {
		t.Fatal("proxy not set")
	}
}
func TestPlayerTelemetry(t *testing.T) {
	s := testStore(t)
	must(t, s.add(Track{ID: "1", Video: "dQw4w9WgXcQ"}))
	must(t, s.play())
	p, e := startPlayer(s)
	must(t, e)
	defer p.close()
	p.starting()
	r, e := http.Get(p.address + "state")
	must(t, e)
	r.Body.Close()
	rev := s.snapshot().Revision
	send := func(v map[string]any) {
		b, e := json.Marshal(v)
		must(t, e)
		r, e := http.Post(p.address+"event", "application/json", strings.NewReader(string(b)))
		must(t, e)
		r.Body.Close()
		if r.StatusCode != 204 {
			t.Fatalf("event HTTP %d", r.StatusCode)
		}
	}
	send(map[string]any{"kind": "playing", "message": "Playing", "revision": rev})
	send(map[string]any{"kind": "progress", "title": "Test title", "position": 12.5, "duration": 200, "revision": rev})
	if got := p.telemetry(); got.Title != "Test title" || got.Position != 12.5 || got.Duration != 200 || p.status() != "Playing" {
		t.Fatal(got, p.status())
	}
	send(map[string]any{"kind": "progress", "title": "stale", "revision": rev - 1})
	if p.telemetry().Title != "Test title" {
		t.Fatal("accepted stale telemetry")
	}
	p.starting()
	if p.telemetry().Title != "" {
		t.Fatal("stale after reload")
	}
}
