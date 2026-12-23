package sandbox

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// A command must not outlive the server: after a crash nobody would record it or be able to stop it, and
// it would go on testing the target. The guard is a small process that waits for the server to end, in
// any way, and then ends the commands it left.

// wrapperName marks the shell around each command (see exec) with the server that owns it.
func wrapperName(server int) string { return "echis-" + strconv.Itoa(server) }

var guardOnce sync.Once

// startGuard starts the guard of this process. Only the server holds the other end of its input, so it
// closes when the server ends, even by SIGKILL.
func startGuard() (err error) {
	guardOnce.Do(func() {
		var in, hold *os.File
		if in, hold, err = os.Pipe(); err != nil {
			return
		}
		defer in.Close()
		cmd := exec.Command(filepath.Join(active.Data, "bin", guardName), strconv.Itoa(os.Getpid()))
		cmd.Env, cmd.Dir, cmd.Stdin = []string{}, "/", in
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // what stops the server must not stop it first
		if err = cmd.Start(); err != nil {
			hold.Close()
			return
		}
		go func() {
			_ = cmd.Wait()
			hold.Close()
		}()
	})
	return err
}

func guard(server int) {
	_, _ = io.Copy(io.Discard, os.Stdin)
	// More than once, for a command that was just starting.
	for _, wait := range []time.Duration{0, 300 * time.Millisecond, time.Second} {
		time.Sleep(wait)
		endCommands(server)
	}
}

// endCommands kills the shell around each command of the server; bubblewrap ends with it and takes
// everything inside the area along.
func endCommands(server int) {
	mark := []byte("\x00" + wrapper + "\x00" + wrapperName(server) + "\x00")
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range dirs {
		line, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || !bytes.HasPrefix(line, []byte("bash\x00-c"+string(mark))) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(dir)); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}
