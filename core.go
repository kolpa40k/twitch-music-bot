package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

type Track struct{ ID, Video, URL, User, Redemption, Broadcaster, Reward string }
type Settlement struct{ ID, Broadcaster, Reward, Status string }
type State struct {
	Queue       []Track
	Current     *Track
	Settlements []Settlement
	Seen        map[string]bool
	Paused      bool
	Volume      int
	Revision    uint64
}
type Store struct {
	mu   sync.Mutex
	path string
	s    State
}

var videoID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func parseVideo(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", errors.New("Нужна ссылка YouTube с http(s)")
	}
	host := strings.ToLower(u.Hostname())
	var id string
	switch host {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else {
			p := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(p) == 2 && (p[0] == "shorts" || p[0] == "live" || p[0] == "embed") {
				id = p[1]
			}
		}
	}
	if !videoID.MatchString(id) {
		return "", errors.New("Некорректная ссылка на видео YouTube")
	}
	return id, nil
}
func randomID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func writeJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func openStore(path string) (*Store, error) {
	s := &Store{path: path, s: State{Seen: map[string]bool{}, Volume: 60, Paused: true}}
	b, e := os.ReadFile(path)
	if e == nil {
		if e = json.Unmarshal(b, &s.s); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if s.s.Seen == nil {
		s.s.Seen = map[string]bool{}
	}
	s.s.Paused = true
	s.s.Revision++
	return s, nil
}
func clone(s State) State {
	n := s
	n.Queue = append([]Track(nil), s.Queue...)
	n.Settlements = append([]Settlement(nil), s.Settlements...)
	n.Seen = make(map[string]bool, len(s.Seen))
	for k, v := range s.Seen {
		n.Seen[k] = v
	}
	if s.Current != nil {
		t := *s.Current
		n.Current = &t
	}
	return n
}
func (s *Store) snapshot() State { s.mu.Lock(); defer s.mu.Unlock(); return clone(s.s) }
func (s *Store) change(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := clone(s.s)
	if e := fn(&n); e != nil {
		return e
	}
	if e := writeJSON(s.path, n); e != nil {
		return fmt.Errorf("Сохранение очереди: %w", e)
	}
	s.s = n
	return nil
}
func advance(s *State) {
	s.Current = nil
	s.Revision++
	if len(s.Queue) > 0 {
		t := s.Queue[0]
		s.Queue = s.Queue[1:]
		s.Current = &t
	}
}
func settle(s *State, t Track, status string) {
	if t.Redemption != "" {
		s.Settlements = append(s.Settlements, Settlement{t.Redemption, t.Broadcaster, t.Reward, status})
	}
}
func (s *Store) add(t Track) error {
	return s.change(func(n *State) error {
		if t.Redemption != "" && n.Seen[t.Redemption] {
			return nil
		}
		if t.Redemption != "" {
			n.Seen[t.Redemption] = true
		}
		if t.Video == "" || len(n.Queue) >= 100 {
			settle(n, t, "CANCELED")
			if t.Redemption == "" {
				return errors.New("Некорректный трек или очередь заполнена")
			}
			return nil
		}
		n.Queue = append(n.Queue, t)
		if n.Current == nil && !n.Paused {
			advance(n)
		}
		return nil
	})
}
func (s *Store) play() error {
	return s.change(func(n *State) error {
		if n.Current == nil {
			advance(n)
		}
		n.Paused = false
		return nil
	})
}
func (s *Store) pause() error { return s.change(func(n *State) error { n.Paused = true; return nil }) }
func (s *Store) volume(v int) error {
	return s.change(func(n *State) error {
		if v < 0 || v > 100 {
			return errors.New("Громкость 0–100")
		}
		n.Volume = v
		return nil
	})
}
func (s *Store) finish(rev uint64, status string) error {
	return s.change(func(n *State) error {
		if n.Current == nil || n.Revision != rev {
			return nil
		}
		settle(n, *n.Current, status)
		advance(n)
		return nil
	})
}
func (s *Store) move(id string, delta int) error {
	return s.change(func(n *State) error {
		for i, t := range n.Queue {
			if t.ID == id {
				j := i + delta
				if j >= 0 && j < len(n.Queue) {
					n.Queue[i], n.Queue[j] = n.Queue[j], n.Queue[i]
				}
				return nil
			}
		}
		return errors.New("Трек не найден")
	})
}
func (s *Store) remove(id string) error {
	return s.change(func(n *State) error {
		for i, t := range n.Queue {
			if t.ID == id {
				settle(n, t, "CANCELED")
				n.Queue = append(n.Queue[:i], n.Queue[i+1:]...)
				return nil
			}
		}
		return errors.New("Трек не найден")
	})
}
func (s *Store) clear() error {
	return s.change(func(n *State) error {
		for _, t := range n.Queue {
			settle(n, t, "CANCELED")
		}
		n.Queue = nil
		return nil
	})
}
func (s *Store) ack(id string) error {
	return s.change(func(n *State) error {
		for i, t := range n.Settlements {
			if t.ID == id {
				n.Settlements = append(n.Settlements[:i], n.Settlements[i+1:]...)
				break
			}
		}
		return nil
	})
}
func (s *Store) retry() error {
	return s.change(func(n *State) error {
		if n.Current != nil {
			n.Revision++
			n.Paused = false
		}
		return nil
	})
}
