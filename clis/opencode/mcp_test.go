package opencode

import (
	"os"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/mcpreg"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestApplyOpencodeSetsEnvToConfigFile(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{}
	command, err := mcpreg.Apply(addMCP, "/opt/bin/agent-manager", dir, "opencode", env)
	testenv.Must(t, err)
	if command != "opencode" {
		t.Fatalf("opencode style should not change the command, got %q", command)
	}
	path := env["OPENCODE_CONFIG"]
	if path == "" {
		t.Fatal("OPENCODE_CONFIG not set")
	}
	content, err := os.ReadFile(path)
	testenv.Must(t, err)
	text := string(content)
	for _, want := range []string{`"/opt/bin/agent-manager"`, `"mcp"`, "{env:AGENT_MANAGER_SESSION_ID}"} {
		if !strings.Contains(text, want) {
			t.Fatalf("config %q missing %q", text, want)
		}
	}
}
