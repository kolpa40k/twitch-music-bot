package main

import (
	"math"
	"strings"
	"testing"
)

func TestWatchCompletion(t *testing.T) {
	s := State{Current: &Track{Video: "T5iI9_N74Jk"}, Revision: 7}
	valid := WatchInfo{Video: s.Current.Video, State: "ended", Position: 242, Duration: 242, Played: true, Ended: true}
	if !watchComplete(s, 7, valid) {
		t.Fatal("valid completion rejected")
	}
	for _, i := range []WatchInfo{
		{Video: s.Current.Video, State: "ad", Position: 242, Duration: 242, Played: true, Ended: true},
		{Video: "M7lc1UVf-VE", State: "ended", Position: 242, Duration: 242, Played: true, Ended: true},
		{Video: s.Current.Video, State: "ended", Position: 1, Duration: 242, Played: true, Ended: true},
		{Video: s.Current.Video, State: "ended", Position: 242, Duration: 242, Played: false, Ended: true},
		{Video: s.Current.Video, State: "ended", Position: math.Inf(1), Duration: 242, Played: true, Ended: true},
	} {
		if watchComplete(s, 7, i) {
			t.Fatalf("accepted invalid completion: %+v", i)
		}
	}
	if watchComplete(s, 6, valid) {
		t.Fatal("accepted stale generation")
	}
	s.Current = nil
	if watchComplete(s, 7, valid) {
		t.Fatal("accepted empty queue")
	}
}
func TestWatchScriptCommand(t *testing.T) {
	n := 12.5
	s := watchScript(WatchCommand{Video: "T5iI9_N74Jk", Revision: 3, PlaySerial: 4, Volume: 40, ApplyVolume: true, Seek: &n})
	for _, v := range []string{`"video":"T5iI9_N74Jk"`, `"revision":3`, `"playSerial":4`, `"volume":40`, `"seek":12.5`, `"applyVolume":true`} {
		if !strings.Contains(s, v) {
			t.Fatal("missing " + v)
		}
	}
}
