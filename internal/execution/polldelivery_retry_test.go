package execution

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/sessioncmd"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/testenv"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

// The pane can receive the text even when the paste acknowledgement
// or the first read after Enter never reaches the driver.
func TestInboxDoesNotAdviseResendingAnUnconfirmedPaste(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	t.Run("capture after Enter", func(t *testing.T) {
		// Fail plain captures, including the baseline, so a composer read
		// never gets a chance to confirm the paste.
		checkUnconfirmedPaste(t, "*'capture-pane -p -t '*) exit 1")
	})
	t.Run("paste timeout", func(t *testing.T) {
		budget := automaticDeliveryTimeout
		automaticDeliveryTimeout = 2 * time.Second
		t.Cleanup(func() { automaticDeliveryTimeout = budget })
		checkUnconfirmedPaste(t, "*paste-buffer*) \"$real\" \"$@\" || exit 1; exec sleep 10")
	})
}

func checkUnconfirmedPaste(t *testing.T, fault string) {
	t.Helper()
	m := buildModel(t)
	tool := m.cfg.CLIs["collapsing-tool"]
	tool.Command = `sh -c 'printf "❯ "; while IFS= read -r line; do printf "received: %s\n" "$line"; done'`
	m.cfg.CLIs["collapsing-tool"] = tool
	sess := spawnedSession(t, m, "collapsing-tool")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "run tests")
	pane := settledPane(t, m, sess.ID, "❯")

	interceptDelivery(t, m.poller, fault)
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err == nil {
		t.Fatal("expected a failed confirmation")
	}
	settledPane(t, m, sess.ID, "received: run tests")
	if state := messageStatus(t, m, sender, id); state.State != "unsubmitted" {
		t.Fatalf("receipt when confirmation failed: %+v", state)
	}
}

func interceptDelivery(t *testing.T, poller *Runner, fault string) {
	t.Helper()
	real, err := exec.LookPath("tmux")
	testenv.Must(t, err)
	dir := t.TempDir()
	script := "#!/bin/sh\nreal=" + tmux.ShellQuote(real) + "\ncase \"$*\" in " + fault + ";; esac\nexec \"$real\" \"$@\"\n"
	testenv.Must(t, os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	poller.tmux, err = tmux.NewWithSocket(testSocket)
	testenv.Must(t, err)
}

// Every tool whose composer was captured gets its Enter again when the
// first one did nothing, on the marker and margins it really draws.
func TestInboxPressesEnterAgainInEveryCapturedComposer(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, frames := range composerFrames(t) {
		t.Run(frames.tool, func(t *testing.T) {
			m := buildModel(t)
			sess := spawnedSession(t, m, frames.replay("drops-enter"))
			sender := senderSession(t, m)
			pane := settledPane(t, m, sess.ID)
			id := sendFrom(t, m, sender, sess.ID, "then open the pull request")
			if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
				t.Fatalf("maybeDeliverInbox: %v", err)
			}
			if state := messageStatus(t, m, sender, id); state.State != "delivered" {
				t.Fatalf("a message the second Enter submitted reads %q", sessioncmd.FormatMessageState(state))
			}
			paneWithout(t, m, sess.ID, capturedDraft)
		})
	}
}

// What the composer shows after the first Enter decides on the second: the
// paste as it was drawn, whatever that looks like and whatever the rows
// under it do, or the next draft, which is the user's to send.
func TestInboxPressesEnterAgainOnlyOnItsOwnPaste(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, tc := range []struct {
		name, body, pasted, status, after string
		retried                           bool
	}{
		{"unfamiliar label", "rebase on main\nthen run the suite", "<6 lines from the clipboard>", "12%", "", true},
		{"tab drawn as spaces", "a\tb", "a       b", "12%", "", true},
		{"status row changes", "rebase on main", "rebase on main", "13%", "", true},
		{"next draft", "rebase on main", "rebase on main", "12%", "my new draft", false},
		{"paste extended", "rebase on main", "rebase on main", "12%", "rebase on main and push", false},
		{"row added below the caret", "rebase on main", "rebase on main", "12%", "rebase on main\r\n  and push", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := buildModel(t)
			tool := paneRules(builtinCLIs(t)["claude"], "")
			after := tc.after
			if after == "" {
				after = tc.pasted
			}
			show := func(draft, status string) string {
				rule := strings.Repeat("─", 20)
				return "printf '\\033[2J\\033[H%s\\r\\n❯ %s\\0337\\r\\n%s\\r\\n  %s\\0338' " +
					rule + " " + tmux.ShellQuote(draft) + " " + rule + " " + tmux.ShellQuote(status) + "; "
			}
			script := filepath.Join(t.TempDir(), "claude.sh")
			testenv.Must(t, os.WriteFile(script, []byte("stty raw -echo; printf '\\033[?2004h'; "+show("", "12%")+`enters=0
while :; do
	keys=$(dd bs=65536 count=1 2>/dev/null | od -An -v -c | tr -d ' \n')
	case "$keys" in
	*201~*) `+show(tc.pasted, "12%")+`;;
	'\r')
		enters=$((enters + 1))
		if [ $enters = 1 ]; then `+show(after, tc.status)+`else `+show("", "sent twice")+`fi ;;
	esac
done
`), 0o600))
			tool.Command = "sh " + tmux.ShellQuote(script)
			m.cfg.CLIs["claude-plain"] = tool
			sess := spawnedSession(t, m, "claude-plain")
			sender := senderSession(t, m)
			id := sendFrom(t, m, sender, sess.ID, tc.body)
			pane := settledPane(t, m, sess.ID, "12%")

			_, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true)
			want := "delivered"
			if tc.retried {
				testenv.Must(t, err)
				settledPane(t, m, sess.ID, "sent twice")
			} else {
				want = "unsubmitted"
				if !errors.Is(err, tmux.ErrUnsubmitted) || !strings.Contains(err.Error(), "draft changed") {
					t.Fatalf("a send whose draft was replaced returned %v", err)
				}
				settledPane(t, m, sess.ID, strings.Split(after, "\r\n")...)
			}
			if state := messageStatus(t, m, sender, id); state.State != want {
				t.Fatalf("receipt = %q, want %s", sessioncmd.FormatMessageState(state), want)
			}
		})
	}
}
