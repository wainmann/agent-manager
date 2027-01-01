package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/YoanWai/agent-manager/internal/mcpreg"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestApplyClaudeWritesConfigAndFlag(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{}
	command, err := mcpreg.Apply(addMCP, "/opt/bin/agent-manager", dir, "claude", env)
	testenv.Must(t, err)
	path := filepath.Join(dir, "mcp-claude.json")
	content, err := os.ReadFile(path)
	testenv.Must(t, err)
	arg, err := configArg(path, content)
	testenv.Must(t, err)
	if want := "claude --mcp-config " + arg; command != want {
		t.Fatalf("command = %q, want %q", command, want)
	}
	var parsed map[string]map[string]struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	}
	testenv.Must(t, json.Unmarshal(content, &parsed))
	server := parsed["mcpServers"]["agent-manager"]
	if server.Command != "/opt/bin/agent-manager" || len(server.Args) != 1 || server.Args[0] != "mcp" {
		t.Fatalf("server = %+v", server)
	}
	if server.Env["AGENT_MANAGER_SESSION_ID"] != "${AGENT_MANAGER_SESSION_ID}" {
		t.Fatalf("env = %v", server.Env)
	}
	if len(env) != 0 {
		t.Fatalf("claude style should not touch env, got %v", env)
	}
}
