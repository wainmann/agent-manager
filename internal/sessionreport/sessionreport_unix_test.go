//go:build !windows

// A Windows launch wires no conversation report (see launch's
// tracksConversations), so nothing there reaches this package.

package sessionreport

import (
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/tmux"
)

const oddCLI = `it's "odd"`

const oddExe = `/opt/a b/it's "here"/agent-manager`

func TestHookCommandQuotesTheBinary(t *testing.T) {
	got := HookCommand(Target{CLI: "codex", Exe: oddExe}, "session_id")
	if want := "exec " + tmux.ShellQuote(oddExe) + " track-conversation --tool codex --key session_id"; got != want {
		t.Fatalf("HookCommand = %q, want %q", got, want)
	}
}

func TestLeftAloneSaysWhatTheSessionRunsOn(t *testing.T) {
	notice := "agent-manager: " + oddCLI + "'s configuration was left as it is, so this session gets what it already holds: its root is relative"
	got := LeftAlone(Target{CLI: oddCLI}, "odd --continue", "its root is relative")
	if !strings.HasPrefix(got, "printf ") || !strings.Contains(got, tmux.ShellQuote(notice)) || !strings.HasSuffix(got, " >&2; odd --continue") {
		t.Fatalf("LeftAlone = %q, want the notice %q quoted, then the command", got, notice)
	}
}
