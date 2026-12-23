package config

// Windows has no /proc: removing the variables is enough for the commands not to inherit them.
func restartWithout([]string, []byte) error { return nil }
func receiveSecrets() error                 { return nil }
