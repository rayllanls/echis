//go:build !windows

package sast

import (
	"os/exec"
	"syscall"
)

// isolate puts the scanner in its own process group so stopping a scan also
// stops the workers it forked.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
