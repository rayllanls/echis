//go:build unix

package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// maxSecrets fits in the buffer of a pipe on every system, so writing never waits for a reader.
const maxSecrets = 4096

// restartWithout replaces this process with a new run of the same program (same PID) that has only the
// given environment. It returns only on failure.
func restartWithout(env []string, data []byte) error {
	if len(data) > maxSecrets {
		return fmt.Errorf("the credentials are longer than %d bytes", maxSecrets)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		return err
	}
	defer syscall.Close(p[0])
	_, err = syscall.Write(p[1], data)
	syscall.Close(p[1])
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, append(env, secretsFD+"="+strconv.Itoa(p[0])))
}

// receiveSecrets reads what restartWithout left in the pipe.
func receiveSecrets() error {
	v, ok := os.LookupEnv(secretsFD)
	if !ok {
		return nil
	}
	_ = os.Unsetenv(secretsFD)
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 3 {
		return fmt.Errorf("invalid %s", secretsFD)
	}
	defer syscall.Close(fd)
	buf := make([]byte, maxSecrets)
	n, err := syscall.Read(fd, buf)
	if err != nil {
		return fmt.Errorf("read the credentials: %w", err)
	}
	return json.Unmarshal(buf[:n], &secrets)
}
