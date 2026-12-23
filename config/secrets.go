package config

import (
	"encoding/json"
	"os"
	"strings"
)

// Every command an agent runs inherits the server's environment, and a target that tricks an agent
// could read the credentials there. HideSecrets moves them into memory at startup.

// secretNames are the variables the commands must not see. POSTGRES_PASSWORD and ARTEX_LLM_PROXY can
// carry a password too.
var secretNames = []string{"ARTEX_PG_DSN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "ARTEX_LLM_PROXY", "POSTGRES_PASSWORD"}

// secretsFD tells the restarted process which file descriptor carries the credentials.
const secretsFD = "ECHIS_SECRETS_FD"

var secrets = map[string]string{}

// Secret returns a credential from the environment, also after HideSecrets removed it from there.
func Secret(name string) string {
	if v, ok := secrets[name]; ok {
		return v
	}
	return os.Getenv(name)
}

// HideSecrets removes the credentials from the environment. Must run before any goroutine reads them.
//
// Removing a variable is not enough on Linux: /proc/<pid>/environ keeps the environment the process
// was started with. So the process starts itself again without them and receives the values through a
// pipe (see restartWithout); that call only returns when it is not possible.
func HideSecrets() error {
	if err := receiveSecrets(); err != nil {
		return err
	}
	found := map[string]string{}
	for _, name := range secretNames {
		if v, ok := os.LookupEnv(name); ok {
			found[name] = v
		}
	}
	var err error
	if len(found) > 0 {
		var clean []string
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			if _, secret := found[name]; !secret {
				clean = append(clean, kv)
			}
		}
		data, _ := json.Marshal(found)
		err = restartWithout(clean, data)
	}
	for name, v := range found {
		secrets[name] = v
		_ = os.Unsetenv(name)
	}
	if protectErr := protectMemory(); err == nil {
		err = protectErr
	}
	return err
}
