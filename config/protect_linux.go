package config

import "syscall"

// protectMemory keeps other processes of the same user from reading this one's memory and environment
// through /proc or ptrace. Programs started from here are not affected.
func protectMemory() error {
	const prSetDumpable = 4
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
