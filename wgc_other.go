//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func captureWindow(string) (uintptr, int, int, error) { return 0, 0, 0, errors.New("Windows only") }
func hideCaptureConsole(*exec.Cmd)                    {}
