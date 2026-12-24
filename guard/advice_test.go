package guard

import (
	"strings"
	"testing"
)

func TestBlockMessage(t *testing.T) {
	const advice = "do not conclude that it is not vulnerable"
	if got := systemBlockMessage("https://example.com is outside the task allowlist; testing is not allowed"); !strings.Contains(got, advice) || !strings.Contains(got, "forbidden") {
		t.Error(got)
	}
	if got := systemBlockMessage("The approval was not granted"); strings.Contains(got, advice) {
		t.Error(got)
	}
}
