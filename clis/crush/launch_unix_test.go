//go:build !windows

package crush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/atomicfile"
	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/launch"
	"github.com/YoanWai/agent-manager/internal/sessionreport"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// tracksConversations says that a launch on this platform wires hooks that
// report conversations. The launch decides it the same way.
const tracksConversations = true

// earlierReporting is the block a launch before this one wrote.
const earlierReporting = `# Begin agent-manager conversation reporting
hook add SessionStart --name agent-manager --command old
# End agent-manager conversation reporting
`

// heldLock writes the configuration an earlier launch fitted with its
// hooks, keeps another writer on its lock for the whole test, and points a
// launch at that directory. It answers the configuration's path.
func heldLock(t *testing.T) string {
	t.Helper()
	configDir := t.TempDir()
	t.Setenv("CRUSH_GLOBAL_CONFIG", configDir)
	path := filepath.Join(configDir, "crushrc")
	testenv.Must(t, os.WriteFile(path, []byte(earlierReporting), 0o644))
	unlock, err := atomicfile.Lock(context.Background(), path)
	testenv.Must(t, err)
	t.Cleanup(func() { testenv.Must(t, unlock()) })
	return path
}

// shortenHookWait bounds the hooks' wait for the test.
func shortenHookWait(t *testing.T, d time.Duration) {
	t.Helper()
	saved := hookWait
	hookWait = d
	t.Cleanup(func() { hookWait = saved })
}

// unwiredLaunch is the command of a Crush launch whose hooks answer reason
// and wire nothing, built by the launch itself.
func unwiredLaunch(t *testing.T, manager *hooks.Manager, reason string) string {
	t.Helper()
	cli, err := CLI()
	testenv.Must(t, err)
	cli.MCP = nil
	cli.StatusHooks = func(sessionreport.Target, string, map[string]string) (string, string, error) { return "", reason, nil }
	command, _, _, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	return command
}

// The block an earlier launch wrote outlives a launch that could not be
// wired: the held lock kept the manager from touching it.
func assertEarlierBlockUntouched(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != earlierReporting {
		t.Fatalf("the reporting block an earlier launch wrote was changed: %q", data)
	}
}

// Crush's hooks write its status from their first event on, and until then
// the row rests on the idle line the launch writes. No flag is added to the
// command: the hooks are in the configuration.
func TestLaunchStartsTheRowOnIdleWithItsHooks(t *testing.T) {
	t.Setenv("CRUSH_GLOBAL_CONFIG", t.TempDir())
	cli, err := CLI()
	testenv.Must(t, err)
	manager := hooks.NewManager(t.TempDir())
	command, env, _, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	if want := bare(t, manager, "cat"); command != want {
		t.Fatalf("command = %q, want the bare launch %q", command, want)
	}
	data, err := os.ReadFile(env[hooks.EnvStatusFile])
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != status.Idle {
		t.Fatalf("initial status = %q, want idle", data)
	}
}

// The line an earlier launch left is cleared before the hooks go in, so an
// empty directory left at its path goes with it. A status line the launch
// cannot clear stops it, since its hooks would report against a file that
// is not theirs.
func TestLaunchStopsWhenAnEarlierStatusLineCannotBeCleared(t *testing.T) {
	t.Setenv("CRUSH_GLOBAL_CONFIG", t.TempDir())
	cli, err := CLI()
	testenv.Must(t, err)
	manager := hooks.NewManager(t.TempDir())
	testenv.Must(t, os.MkdirAll(manager.StatusFile("abcd1234"), 0o755))
	testenv.Must(t, os.WriteFile(filepath.Join(manager.StatusFile("abcd1234"), "left"), nil, 0o644))
	if _, _, _, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, ""); err == nil {
		t.Fatal("the launch succeeded with a status line it could not clear")
	}
}

// The step starts the row on idle itself, and a status line it cannot
// write is returned rather than left to a hook that never fires.
func TestHooksReturnAFailureToStartTheRow(t *testing.T) {
	t.Setenv("CRUSH_GLOBAL_CONFIG", t.TempDir())
	target := sessionreport.Target{CLI: "crush", Exe: "/opt/bin/agent-manager", StatusFile: filepath.Join(t.TempDir(), "abcd1234.status"), Cwd: t.TempDir()}
	testenv.Must(t, os.Mkdir(target.StatusFile, 0o755))
	testenv.Must(t, os.WriteFile(filepath.Join(target.StatusFile, "left"), nil, 0o644))
	if _, _, err := addHooks(target, "cat", map[string]string{}); err == nil {
		t.Fatal("the hooks went in over a status line they cannot write")
	}
}

// A lock another writer holds for the whole registration starts the session
// without the tools, and without making the hooks wait on the same holder.
// No status line stays behind for a launch whose hooks will never write.
func TestLaunchStartsUnwiredWhileTheRegistrationLockIsHeld(t *testing.T) {
	path := heldLock(t)
	shortenRegistration(t, 300*time.Millisecond)
	shortenHookWait(t, 300*time.Millisecond)
	cli, err := CLI()
	testenv.Must(t, err)
	manager := hooks.NewManager(t.TempDir())
	testenv.Must(t, os.MkdirAll(manager.Dir(), 0o755))
	testenv.Must(t, os.WriteFile(manager.StatusFile("abcd1234"), []byte(status.Idle), 0o644))
	started := time.Now()
	command, env, warning, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	if !strings.Contains(warning, "crush MCP registration did not finish within 300ms") {
		t.Fatalf("warning = %q, want the registration's deadline", warning)
	}
	if want := unwiredLaunch(t, manager, "crush MCP registration did not finish within 300ms"); command != want {
		t.Fatalf("command = %q, want the pane's notice naming the registration's deadline, not a second wait: %q", command, want)
	}
	if _, set := env[hooks.EnvStatusFile]; set {
		t.Fatalf("an unwired launch was given the status file %q", env[hooks.EnvStatusFile])
	}
	if _, err := os.Stat(manager.StatusFile("abcd1234")); !os.IsNotExist(err) {
		t.Fatalf("an earlier launch's status line outlived an unwired launch: %v", err)
	}
	if waited := time.Since(started); waited > 2*time.Second {
		t.Fatalf("the launch waited %s on the lock", waited)
	}
	assertEarlierBlockUntouched(t, path)
}

// With the tools off only the hooks wait on the lock, and a held one starts
// the session unwired the same way, with nothing to warn about.
func TestLaunchStartsUnwiredWhileOnlyTheHooksLockIsHeld(t *testing.T) {
	path := heldLock(t)
	shortenHookWait(t, 300*time.Millisecond)
	cli, err := CLI()
	testenv.Must(t, err)
	cli.MCP = nil
	manager := hooks.NewManager(t.TempDir())
	command, env, warning, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	if warning != "" {
		t.Fatalf("warning = %q, want none with the tools off", warning)
	}
	if want := unwiredLaunch(t, manager, "crush's configuration stayed locked for 300ms"); command != want {
		t.Fatalf("command = %q, want the pane's notice naming the lock: %q", command, want)
	}
	if _, set := env[hooks.EnvStatusFile]; set {
		t.Fatalf("an unwired launch was given the status file %q", env[hooks.EnvStatusFile])
	}
	if _, err := os.Stat(manager.StatusFile("abcd1234")); !os.IsNotExist(err) {
		t.Fatalf("an unwired launch wrote a status line: %v", err)
	}
	assertEarlierBlockUntouched(t, path)
}

// A launch with the MCP server turned off still writes its hooks and no MCP
// declaration, so the CLI runs without the server.
func TestLaunchWithoutMCPRegistersNoServer(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CRUSH_GLOBAL_CONFIG", configDir)
	cli, err := CLI()
	testenv.Must(t, err)
	cli.MCP = nil
	_, env, _, err := launch.Environment(hooks.NewManager(t.TempDir()), "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	data, err := os.ReadFile(filepath.Join(configDir, "crushrc"))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, "hook add SessionStart --name agent-manager") || strings.Contains(text, "mcp add agent-manager") {
		t.Fatalf("crushrc = %q", text)
	}
	if env["CRUSH_CLIENT_SERVER"] != "0" {
		t.Fatalf("a launch without MCP left the shared backend on for its hooks: CRUSH_CLIENT_SERVER=%q", env["CRUSH_CLIENT_SERVER"])
	}
}
