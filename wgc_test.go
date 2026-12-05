package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestCaptureGeometry(t *testing.T) {
	g, e := makeGeometry(42, 1280, 800, 640, 100, 600, 500, frameRect{.1, .2, .8, .6})
	if e != nil || g.Left != 702 || g.Top != 202 || g.Right != 102 || g.Bottom != 302 {
		t.Fatalf("%+v %v", g, e)
	}
	if _, e = makeGeometry(42, 1280, 800, 640, 100, 700, 500, frameRect{0, 0, 1, 1}); e == nil {
		t.Fatal("out of bounds accepted")
	}
	s := strings.Join(captureArgs(g, 60), " ")
	for _, x := range []string{"hwnd=42", "crop_left=702", "max_framerate=60", "hwdownload", "image2pipe"} {
		if !strings.Contains(s, x) {
			t.Fatal(x)
		}
	}
}
func TestCaptureJPEGStream(t *testing.T) {
	a := []byte{0xff, 0xd8, 1, 2, 0xff, 0xd9}
	b := []byte{0xff, 0xd8, 3, 4, 0xff, 0xd9}
	stream := append([]byte{0, 1}, a...)
	stream = append(stream, b...)
	var got [][]byte
	e := readJPEGs(bytes.NewReader(stream), func(x []byte) { got = append(got, x) })
	if e != io.EOF || len(got) != 2 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], b) {
		t.Fatalf("%v %v", got, e)
	}
}
