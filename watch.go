package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

//go:embed watch.js
var watchJS string

type WatchCommand struct {
	Video       string   `json:"video"`
	Revision    uint64   `json:"revision"`
	Paused      bool     `json:"paused"`
	Volume      int      `json:"volume"`
	PlaySerial  uint64   `json:"playSerial"`
	ApplyPlay   bool     `json:"applyPlay"`
	ApplyVolume bool     `json:"applyVolume"`
	Seek        *float64 `json:"seek,omitempty"`
}
type WatchInfo struct {
	Video    string  `json:"video"`
	State    string  `json:"state"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Played   bool    `json:"played"`
	Ended    bool    `json:"ended"`
}

func watchScript(c WatchCommand) string {
	b, _ := json.Marshal(c)
	return "(" + watchJS + ")(" + string(b) + ")"
}

// Only accept telemetry from the exact queued video and current generation.
func watchComplete(s State, rev uint64, i WatchInfo) bool {
	return s.Current != nil && s.Revision == rev && s.Current.Video == i.Video && i.State == "ended" && i.Played && i.Ended && i.Duration > 0 && i.Position >= i.Duration-1 && !math.IsNaN(i.Position) && !math.IsInf(i.Position, 0) && !math.IsInf(i.Duration, 0)
}
func watchMessage(i WatchInfo) string {
	switch i.State {
	case "playing":
		return "Играет • обычный YouTube"
	case "paused":
		return "Пауза • обычный YouTube"
	case "ad":
		return "Реклама YouTube • ожидаем трек"
	case "waiting":
		return "Загрузка видео…"
	case "blocked":
		return "Нажми ▶ внутри YouTube для начала"
	case "different":
		return "Открыта другая страница. Нажми «Играть», чтобы вернуться к треку."
	case "error":
		return "YouTube сообщил об ошибке видео. Можно повторить или вернуть баллы."
	case "ended":
		return "Трек завершён"
	default:
		return fmt.Sprintf("YouTube: %s", i.State)
	}
}

// Keep the play request pending for a bounded time, but never force playback
// forever (the user may pause directly on YouTube).
const watchLoadTimeout = 45 * time.Second
