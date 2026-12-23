//go:build !linux

package sandbox

import "os/exec"

func killTogether(*exec.Cmd) {}

func startGuard() error { return nil }

// Outside Linux every command is refused (see prepare), so there is no network to limit.
type networks struct{}

func (*networks) remove(string) {}

var nets *networks

// SetNetwork limits the network of the commands.
func SetNetwork(func(owner string) (*Network, error)) error { return nil }

// NetworkProblem is why the network cannot be limited here, or "".
func NetworkProblem() string { return "" }
