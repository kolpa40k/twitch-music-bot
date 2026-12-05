//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var findWindow = user32.NewProc("FindWindowW")
var getWindowPID = user32.NewProc("GetWindowThreadProcessId")
var getClientRect = user32.NewProc("GetClientRect")
var isIconic = user32.NewProc("IsIconic")
var isWindowVisible = user32.NewProc("IsWindowVisible")

func captureWindow(title string) (uintptr, int, int, error) {
	p, e := syscall.UTF16PtrFromString(title)
	if e != nil {
		return 0, 0, 0, e
	}
	h, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(p)))
	var pid uint32
	getWindowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	min, _, _ := isIconic.Call(h)
	visible, _, _ := isWindowVisible.Call(h)
	if h == 0 || pid != uint32(os.Getpid()) || min != 0 || visible == 0 {
		return 0, 0, 0, fmt.Errorf("bot window not available")
	}
	var r struct{ L, T, R, B int32 }
	ok, _, _ := getClientRect.Call(h, uintptr(unsafe.Pointer(&r)))
	if ok == 0 || r.R <= 0 || r.B <= 0 {
		return 0, 0, 0, fmt.Errorf("invalid client area")
	}
	return h, int(r.R), int(r.B), nil
}
func hideCaptureConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
