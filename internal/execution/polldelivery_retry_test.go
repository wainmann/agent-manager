package execution

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/testenv"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

// Muse can put the editor beside the marker or below it. A hint
// starts at the empty caret. A caret parked past it gives no margin.
func TestComposerPadding(t *testing.T) {
	for _, tc := range []struct {
		pane, marker string
		x, y         int
		want         string
	}{
		{"  ┃  Ask anything…", "  ┃", 5, 0, "  "},
		{"  ┃", "  ┃", 5, 0, "  "},
		{"  ┃  Ask anything…", "  ┃", 8, 0, ""},
		{"❯\n  Type @ to search and insert workspace file paths", "❯", 2, 1, "\n  "},
		{"❯\n\n───", "❯", 2, 1, "\n  "},
		{"❯\n───", "❯", 2, 0, ""},
	} {
		if got := composerPadding(tc.pane, tc.marker, tc.x, tc.y); got != tc.want {
			t.Errorf("padding in %q at %d,%d = %q, want %q", tc.pane, tc.x, tc.y, got, tc.want)
		}
	}
}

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
	tool := m.cfg.Tools["collapsing-tool"]
	tool.Command = `sh -c 'printf "❯ "; while IFS= read -r line; do printf "received: %s\n" "$line"; done'`
	m.cfg.Tools["collapsing-tool"] = tool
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

const slowSnapshot = "*'capture-pane -p -S -1 '*) exec sleep 10"
const failedSnapshot = "*'capture-pane -p -S -1 '*) exit 1"

// A failed optional history read still leaves the earlier echo. An
// unchanged collapsed paste needs Enter a second time.
func TestInboxRetriesACollapsedPasteWithoutASnapshot(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	t.Run("slow", func(t *testing.T) { checkCollapsedRetry(t, slowSnapshot) })
	t.Run("unavailable", func(t *testing.T) { checkCollapsedRetry(t, failedSnapshot) })
}

func checkCollapsedRetry(t *testing.T, fault string) {
	t.Helper()
	m := buildModel(t)
	sess := spawnedSession(t, m, "claude-plain")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "run tests")
	pane := settledPane(t, m, sess.ID, "Try ")
	interceptDelivery(t, m.poller, fault)
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
		t.Fatal(err)
	}
	if state := messageStatus(t, m, sender, id); state.State != "delivered" {
		t.Fatalf("receipt after retry = %+v", state)
	}
	if after := composerHoldsPaste(t, m, sess.ID); after != "" {
		t.Fatalf("paste still there after retry:\n%s", after)
	}
}

// A fresh draft may replace the paste between two reads of the composer.
// A second Enter would submit that text on the user's behalf.
func TestInboxDoesNotSubmitTheNextDraft(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	t.Run("with snapshot", func(t *testing.T) { checkNewDraft(t, "") })
	t.Run("slow snapshot", func(t *testing.T) { checkNewDraft(t, slowSnapshot) })
	t.Run("failed snapshot", func(t *testing.T) { checkNewDraft(t, failedSnapshot) })
}

func checkNewDraft(t *testing.T, fault string) {
	t.Helper()
	m := buildModel(t)
	cfg, err := config.Default()
	testenv.Must(t, err)
	m.poller.engine, err = status.NewEngine(cfg)
	testenv.Must(t, err)
	tool := cfg.Tools["claude"]
	tool.Command = `sh -c 'stty raw -echo; printf "\033[?2004h❯ "; p=0; ` +
		`while :; do c=$(dd bs=65536 count=1 2>/dev/null | od -An -v -c | tr -d " \n"); ` +
		`case "$c" in *201~*) p=1; printf "[Pasted text #1 +6 lines]";; ` +
		`"\\r") if [ $p = 1 ]; then p=2; printf "\r\n❯ my new draft"; ` +
		`elif [ $p = 2 ]; then printf " !extra\r\n❯ "; fi;; esac; done' --`
	m.cfg.Tools["claude"] = tool
	sess := spawnedSession(t, m, "claude")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "❯")
	if fault != "" {
		interceptDelivery(t, m.poller, fault)
	}
	_, err = m.poller.maybeDeliverInbox(sess, pane, status.Waiting, true)
	after := settledPane(t, m, sess.ID, "my new draft")
	if strings.Contains(after, "!extra") {
		t.Fatalf("a retry submitted the user's draft:\n%s", after)
	}
	if !errors.Is(err, tmux.ErrUnsubmitted) || !strings.Contains(err.Error(), "pane changed") {
		t.Fatalf("an uncertain submit returned %v", err)
	}
	state := messageStatus(t, m, sender, id)
	if state.State != "unsubmitted" || !strings.Contains(state.Reason, "may already have been sent") {
		t.Fatalf("an uncertain submit reads %+v", state)
	}
	if queued, err := m.store.QueuedCount(sess.ID); err != nil || queued != 0 {
		t.Fatalf("queued after the draft changed = %d, %v", queued, err)
	}
}
