package main

import (
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oembed":
			if r.URL.Query().Get("url") != "https://www.youtube.com/watch?v=T5iI9_N74Jk" {
				t.Error("incorrect video URL")
			}
			io.WriteString(w, `{"title":"Kanye West - Home","thumbnail_url":"https://untrusted.invalid/"}`)
		case "/vi/T5iI9_N74Jk/hqdefault.jpg":
			jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 16, 9)), nil)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := &http.Client{Transport: rewriteTransport{server.URL}}
	m, e := fetchMetadata(context.Background(), c, "T5iI9_N74Jk")
	must(t, e)
	if m.Title != "Kanye West - Home" || len(m.Thumbnail) < 4 {
		t.Fatal(m)
	}
	if _, e := fetchMetadata(context.Background(), c, "bad"); e == nil {
		t.Fatal("invalid id accepted")
	}
}
func TestFailureActions(t *testing.T) {
	for code, want := range map[int]string{101: "watch", 150: "watch", 2: "refund", 100: "refund", 5: "retry", 153: "retry"} {
		if failureAction(code) != want {
			t.Fatal(code)
		}
	}
	u, e := watchURL("T5iI9_N74Jk")
	must(t, e)
	if u.String() != "https://www.youtube.com/watch?v=T5iI9_N74Jk" {
		t.Fatal(u)
	}
	if _, e := watchURL("evil"); e == nil {
		t.Fatal("invalid ID accepted")
	}
}
func TestFailureEventAndRefund(t *testing.T) {
	s := testStore(t)
	must(t, s.add(Track{ID: "1", Video: "T5iI9_N74Jk", Redemption: "r"}))
	must(t, s.play())
	p, e := startPlayer(s)
	must(t, e)
	defer p.close()
	rev := s.snapshot().Revision
	r, e := http.Post(p.address+"event", "application/json", strings.NewReader(`{"kind":"error","code":150,"revision":`+strconv.FormatUint(rev, 10)+`,"message":"blocked"}`))
	must(t, e)
	r.Body.Close()
	if r.StatusCode != 204 || p.failed().Code != 150 || p.failed().Revision != rev {
		t.Fatal(p.failed())
	}
	if len(s.snapshot().Settlements) != 0 {
		t.Fatal("premature refund")
	}
	p.enterWatch()
	r, e = http.Post(p.address+"event", "application/json", strings.NewReader(`{"kind":"ended","revision":`+strconv.FormatUint(rev, 10)+`}`))
	must(t, e)
	r.Body.Close()
	if s.snapshot().Current == nil {
		t.Fatal("stale iframe event settled watch mode")
	}
	must(t, s.finish(rev, "CANCELED"))
	must(t, s.finish(rev, "CANCELED"))
	if len(s.snapshot().Settlements) != 1 || s.snapshot().Settlements[0].Status != "CANCELED" {
		t.Fatal(s.snapshot())
	}
}
