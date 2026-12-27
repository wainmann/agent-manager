package crush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/atomicfile"
	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/launch"
	"github.com/YoanWai/agent-manager/internal/mcpreg"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// earlierRegistration is the block a launch before this one wrote.
const earlierRegistration = `# Begin agent-manager MCP registration
mcp add agent-manager --type stdio --command old
# End agent-manager MCP registration
`

// bare is the command Crush runs with none of its steps, for a launch that
// starts command.
func bare(t *testing.T, manager *hooks.Manager, command string) string {
	t.Helper()
	cli, err := CLI()
	testenv.Must(t, err)
	cli.Adapter = config.Adapter{}
	launched, _, _, err := launch.Environment(manager, "crush", cli, command, "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	return launched
}

// shortenRegistration bounds the registration's wait for the test.
func shortenRegistration(t *testing.T, d time.Duration) {
	t.Helper()
	saved := mcpreg.RegistrationTimeout
	mcpreg.RegistrationTimeout = d
	t.Cleanup(func() { mcpreg.RegistrationTimeout = saved })
}

// A registration that runs out of its time on a held lock writes nothing,
// so what an earlier launch wrote stays and keeps serving the session. The
// warning says that rather than that the session has no tools, and the
// session keeps its own backend.
func TestLaunchWhoseRegistrationTimesOutKeepsWhatIsThere(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CRUSH_GLOBAL_CONFIG", configDir)
	path := filepath.Join(configDir, "crushrc")
	testenv.Must(t, os.WriteFile(path, []byte(earlierRegistration), 0o644))
	unlock, err := atomicfile.Lock(context.Background(), path)
	testenv.Must(t, err)
	t.Cleanup(func() { testenv.Must(t, unlock()) })
	shortenRegistration(t, 300*time.Millisecond)
	cli, err := CLI()
	testenv.Must(t, err)

	_, env, warning, err := launch.Environment(hooks.NewManager(t.TempDir()), "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
	testenv.Must(t, err)
	if got := env["CRUSH_CLIENT_SERVER"]; got != "0" {
		t.Fatalf("the backend is %q, want the session's own", got)
	}
	for _, want := range []string{
		"crush MCP registration did not finish within 300ms",
		"nothing was written, so the session has whatever registration is already there",
		"the next launch tries again",
	} {
		if !strings.Contains(warning, want) {
			t.Fatalf("warning %q does not say %q", warning, want)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != earlierRegistration {
		t.Fatalf("what the earlier launch wrote was changed: %q, %v", data, err)
	}
}

// Crush reads its configuration from a relative root under the session's
// directory, so a directory a caller chose would decide where the manager
// writes its blocks. Such a launch leaves the configuration alone and
// warns; a directory the user's own session chose is written. Every launch
// keeps its own backend, whatever the configuration it runs on holds.
func TestLaunchLeavesARelativeConfigurationToACaller(t *testing.T) {
	for name, tc := range map[string]struct {
		mcp, spawnedBy string
		written        bool
	}{
		"the user's own session":                 {"crush", "", true},
		"a caller's session":                     {"crush", "caller-1", false},
		"a caller's session with MCP turned off": {"none", "caller-1", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			manager := hooks.NewManager(t.TempDir())
			cli, err := CLI()
			testenv.Must(t, err)
			if tc.mcp == "none" {
				cli.MCP = nil
			}
			command, env, warning, err := launch.Environment(manager, "crush", cli, "cat", "abcd1234", dir, time.Time{}, map[string]string{"CRUSH_GLOBAL_CONFIG": "config"}, tc.spawnedBy)
			testenv.Must(t, err)
			_, statErr := os.Stat(filepath.Join(dir, "config", "crushrc"))
			if written := statErr == nil; written != tc.written {
				t.Fatalf("crushrc under the session's directory: written %v want %v, warning %q", written, tc.written, warning)
			}
			if tc.written && warning != "" {
				t.Fatalf("a written configuration warned %q", warning)
			}
			if !tc.written && !strings.Contains(warning, "the manager wrote nothing there, and the session has what that configuration already holds") {
				t.Fatalf("a configuration left alone warned %q", warning)
			}
			if got := env["CRUSH_CLIENT_SERVER"]; got != "0" {
				t.Fatalf("the backend is %q, want the session's own", got)
			}
			if _, reporting := env[hooks.EnvStatusFile]; reporting != (tc.written && tracksConversations) {
				t.Fatalf("status file in the launch's environment: %v want %v", reporting, tc.written && tracksConversations)
			}
			if notice := strings.Contains(command, "configuration was left as it is"); notice != (!tc.written && tracksConversations) {
				t.Fatalf("pane notice present %v want %v, command %q", notice, !tc.written && tracksConversations, command)
			}
		})
	}
}

// Crush's shared backend runs every window's hooks with the environment of
// the terminal that started it, so a later row's reports would name the
// row that started the server. Every launch keeps the session in local
// mode, whether or not it registers the MCP server.
func TestLaunchKeepsTheSessionInLocalMode(t *testing.T) {
	for name, mcp := range map[string]bool{"the MCP server registered": true, "no MCP server registered": false} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CRUSH_GLOBAL_CONFIG", t.TempDir())
			cli, err := CLI()
			testenv.Must(t, err)
			if !mcp {
				cli.MCP = nil
			}
			_, env, _, err := launch.Environment(hooks.NewManager(t.TempDir()), "crush", cli, "cat", "abcd1234", t.TempDir(), time.Time{}, nil, "")
			testenv.Must(t, err)
			if env["CRUSH_CLIENT_SERVER"] != "0" {
				t.Fatalf("a launch left the shared backend on for its session: CRUSH_CLIENT_SERVER=%q", env["CRUSH_CLIENT_SERVER"])
			}
		})
	}
}
