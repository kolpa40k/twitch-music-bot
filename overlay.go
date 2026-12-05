package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

//go:embed overlay.html
var overlayHTML string

type overlayState struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	User    string `json:"user"`
	Cost    int    `json:"cost"`
	Cover   bool   `json:"cover"`
	Paused  bool   `json:"paused"`
	Capture string `json:"capture"`
}

func overlayHandler(s *Store, m *Metadata, configPath string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/overlay", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, overlayHTML)
	})
	mux.HandleFunc("/overlay/state", func(w http.ResponseWriter, r *http.Request) {
		n := s.snapshot()
		out := overlayState{Paused: n.Paused, Capture: desktopCapture.info()}
		if t := n.Current; t != nil {
			meta := m.get(t.Video)
			out.ID = t.ID
			out.Title = meta.Title
			if out.Title == "" {
				out.Title = t.Video
			}
			out.User = t.User
			out.Cover = len(meta.Thumbnail) > 0
			if t.Redemption != "" {
				cfg := defaultConfig()
				if b, e := os.ReadFile(configPath); e == nil && json.Unmarshal(b, &cfg) == nil {
					out.Cost = cfg.Cost
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/overlay/frame", func(w http.ResponseWriter, r *http.Request) {
		n := s.snapshot()
		if n.Current == nil || n.Current.ID != r.URL.Query().Get("id") {
			http.NotFound(w, r)
			return
		}
		b := overlayFrames.get(n.Current.ID, n.Revision)
		if len(b) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
	})
	mux.HandleFunc("/overlay/next", func(w http.ResponseWriter, r *http.Request) {
		n := s.snapshot()
		if n.Current == nil || n.Current.ID != r.URL.Query().Get("id") {
			http.NotFound(w, r)
			return
		}
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		ctx, cancel := context.WithTimeout(r.Context(), 900*time.Millisecond)
		defer cancel()
		b, seq := overlayFrames.next(ctx, n.Current.ID, n.Revision, after)
		latest := s.snapshot()
		if latest.Current == nil || latest.Current.ID != n.Current.ID || latest.Revision != n.Revision {
			http.NotFound(w, r)
			return
		}
		if len(b) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Frame-Sequence", strconv.FormatUint(seq, 10))
		w.Write(b)
	})
	mux.HandleFunc("/overlay/cover", func(w http.ResponseWriter, r *http.Request) {
		n := s.snapshot()
		if n.Current == nil || n.Current.ID != r.URL.Query().Get("id") {
			http.NotFound(w, r)
			return
		}
		b := m.get(n.Current.Video).Thumbnail
		if len(b) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(b)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:8765" && r.Host != "localhost:8765" {
			http.Error(w, "invalid host", 403)
			return
		}
		if r.Method != "GET" {
			http.Error(w, "method not allowed", 405)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
func startOverlay(s *Store, m *Metadata, configPath string) func() {
	l, e := net.Listen("tcp", "127.0.0.1:8765")
	if e != nil {
		log.Printf("Overlay: %v", e)
		return func() {}
	}
	srv := &http.Server{Handler: overlayHandler(s, m, configPath), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second}
	go func() {
		if e := srv.Serve(l); e != nil && e != http.ErrServerClosed {
			log.Print(e)
		}
	}()
	log.Print("Overlay: http://127.0.0.1:8765/overlay")
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}
}
