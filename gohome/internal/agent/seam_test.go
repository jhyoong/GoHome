package agent

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestNoTUIImport(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go binary not found in PATH; skipping seam check")
	}

	const internal = "github.com/jhyoong/GoHome/gohome/internal/"
	out, err := exec.Command("go", "list", "-deps", internal+"agent", internal+"llm").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	for _, pkg := range []string{"agent", "llm", "llm/anthropic", "llm/openai", "llm/common", "tools", "guard", "session"} {
		if !slices.Contains(deps, internal+pkg) {
			t.Errorf("%s is not checked: agent and llm no longer import it", pkg)
		}
	}
	if slices.Contains(deps, internal+"tui") {
		t.Error("agent, llm or a package they import depends on tui (seam violation)")
	}
}
