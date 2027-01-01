//go:build !windows

package claude

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/clitest"
	"github.com/YoanWai/agent-manager/internal/mcpreg"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// Claude Code will not start when a config path under macOS's
// ~/Library/Application Support is followed by another config flag, so
// neither flag names its file: each carries the JSON the manager wrote,
// on one line, as one argument.
func TestLaunchHandsClaudeItsConfigsInline(t *testing.T) {
	target := clitest.Target(t)
	target.HooksDir = t.TempDir() + "/Application Support/agent-manager/hooks"
	target.SettingsFile = target.HooksDir + "/row.settings.json"
	command, err := mcpreg.Apply(addMCP, "/opt/bin/agent-manager", target.HooksDir, "claude", map[string]string{})
	testenv.Must(t, err)
	command, err = addHooks(target, command)
	testenv.Must(t, err)
	if strings.Contains(command, "\n") {
		t.Fatalf("command spans lines: %q", command)
	}

	// The arguments as the shell hands them to Claude Code.
	out, err := exec.Command("sh", "-c", "set -- "+strings.TrimPrefix(command, "claude ")+`; printf '%s\0' "$@"`).Output()
	testenv.Must(t, err)
	args := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(args) != 4 || args[0] != "--mcp-config" || args[2] != "--settings" {
		t.Fatalf("arguments = %q", args)
	}
	var mcp struct {
		MCPServers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(args[1]), &mcp); err != nil || mcp.MCPServers["agent-manager"].Command != "/opt/bin/agent-manager" {
		t.Fatalf("--mcp-config %q is not the MCP config: %v", args[1], err)
	}
	var settings settingsFile
	if err := json.Unmarshal([]byte(args[3]), &settings); err != nil || len(settings.Hooks) == 0 {
		t.Fatalf("--settings %q is not the hook settings: %v", args[3], err)
	}
}

func TestConfigArgRejectsContentThatIsNotJSON(t *testing.T) {
	if arg, err := configArg("/x/settings.json", []byte("{not json")); err == nil {
		t.Fatalf("configArg = %q, want an error", arg)
	}
}
