//go:build windows

package sast

import "os/exec"

func isolate(*exec.Cmd) {}
