//go:build windows

package crush

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/launch"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// tracksConversations says that a launch on this platform wires hooks that
// report conversations. The launch decides it the same way.
const tracksConversations = false

// Crush wires no hooks on Windows, so a launch there names no status file
// and writes no idle line: the pane decides.
func TestLaunchWiresNoHooksOnWindows(t *testing.T) {
	bin := t.TempDir()
	// npm installs a .ps1 beside every .cmd; a batch shim alone fails
	// installation validation.
	for _, name := range []string{"crush.cmd", "crush.ps1"} {
		testenv.Must(t, os.WriteFile(filepath.Join(bin, name), nil, 0o755))
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CRUSH_GLOBAL_CONFIG", t.TempDir())
	cli, err := CLI()
	testenv.Must(t, err)
	// The stand-ins answer no version ask.
	cli.MinimumVersion = ""
	manager := hooks.NewManager(t.TempDir())
	_, env, _, err := launch.Environment(manager, "crush", cli, cli.Command, "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	if env[hooks.EnvStatusFile] != "" {
		t.Fatalf("status path = %q, want none without hooks", env[hooks.EnvStatusFile])
	}
	if _, err := os.Stat(manager.StatusFile("abcd1234")); !os.IsNotExist(err) {
		t.Fatalf("an idle status exists without hooks: %v", err)
	}
}
