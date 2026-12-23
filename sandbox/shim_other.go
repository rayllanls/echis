//go:build !linux

package sandbox

import "os/exec"

func killTogether(*exec.Cmd) {}
