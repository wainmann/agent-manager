package execution

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/sessioncmd"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/testenv"
	"github.com/YoanWai/agent-manager/internal/tmux"
	"github.com/charmbracelet/x/ansi"
)

// The draft every captured frame holds.
const capturedDraft = "fix the login bug"

// A draft someone typed and left with the caret at its start has no text
// before the caret. The queue waits behind it, in every tool whose empty
// composer was captured, and goes on once the draft is cleared.
func TestInboxHoldsTheQueueBehindADraftWithTheCaretAtItsStart(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, frames := range composerFrames {
		t.Run(frames.tool, func(t *testing.T) {
			m := buildModel(t)
			sess := spawnedSession(t, m, frames.replay("composer-draft-start"))
			sender := senderSession(t, m)
			id := sendFrom(t, m, sender, sess.ID, "then open the pull request")
			pane := settledPane(t, m, sess.ID, capturedDraft)
			if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
				t.Fatalf("a pass over a draft with the caret at its start delivered %v, %v", delivered, err)
			}
			if state := messageStatus(t, m, sender, id); state.State != "queued" {
				t.Fatalf("a message behind a draft reads %q", sessioncmd.FormatMessageState(state))
			}
			if after := settledPane(t, m, sess.ID, capturedDraft); after != pane {
				t.Fatalf("the draft changed under a held message:\n%s", ansi.Strip(after))
			}

			if err := m.tmux.SendKeys(sess.ID, "C-u"); err != nil {
				t.Fatal(err)
			}
			pane = paneWithout(t, m, sess.ID, capturedDraft)
			if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
				t.Fatalf("maybeDeliverInbox: %v", err)
			}
			if state := messageStatus(t, m, sender, id); state.State != "delivered" {
				t.Fatalf("a message was not delivered once the draft was cleared: %q", sessioncmd.FormatMessageState(state))
			}
		})
	}
}

// The hint a tool draws after the caret of its empty composer is not a
// draft, so it holds nothing back.
func TestInboxDeliversIntoAnEmptyComposerShowingItsHint(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, frames := range composerFrames {
		t.Run(frames.tool, func(t *testing.T) {
			m := buildModel(t)
			sess := spawnedSession(t, m, frames.replay("composer-empty"))
			sender := senderSession(t, m)
			pane := settledPane(t, m, sess.ID)
			id := sendFrom(t, m, sender, sess.ID, "then open the pull request")
			if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
				t.Fatalf("maybeDeliverInbox: %v", err)
			}
			if state := messageStatus(t, m, sender, id); state.State != "delivered" {
				t.Fatalf("a message to an empty composer reads %q", sessioncmd.FormatMessageState(state))
			}
		})
	}
}

// Under NO_COLOR Claude Code draws its hint without the faint pen that
// tells it from a draft. The gate cannot tell them apart there, and reads
// the text before the caret alone rather than hold the queue for good.
func TestInboxDeliversIntoAnEmptyComposerDrawnWithoutColor(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, composerFrame{"claude", "2.1.335"}.replay("composer-empty-no-color"))
	sender := senderSession(t, m)
	pane := settledPane(t, m, sess.ID, "Try ")
	if strings.Contains(pane, "\x1b[") {
		t.Fatalf("fixture no longer reproduces NO_COLOR: the pane carries a pen:\n%q", pane)
	}
	id := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
		t.Fatalf("maybeDeliverInbox: %v", err)
	}
	if state := messageStatus(t, m, sender, id); state.State != "delivered" {
		t.Fatalf("a message to an empty composer drawn without color reads %q", sessioncmd.FormatMessageState(state))
	}
}

// A paste a send left unsent is still in the composer after the manager
// restarts, which forgets every send before it. The next message waits
// behind it there too, with the caret at its start.
func TestInboxHoldsTheQueueBehindAPasteLeftUnsentBeforeARestart(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, "claude-stranded")
	sender := senderSession(t, m)
	sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "Try ")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); !errors.Is(err, tmux.ErrUnsubmitted) {
		t.Fatalf("a paste no Enter submitted reported %v", err)
	}

	restartManager(t, m)
	next := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	pane = settledPane(t, m, sess.ID, "[Pasted text")
	if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
		t.Fatalf("a pass after a restart over an unsent paste delivered %v, %v", delivered, err)
	}
	if state := messageStatus(t, m, sender, next); state.State != "queued" {
		t.Fatalf("a message behind a paste left before a restart reads %q", sessioncmd.FormatMessageState(state))
	}
}

// restartManager replaces the harness's runner with a new one over the same
// store and tmux server, the way a manager that restarted finds them.
func restartManager(t *testing.T, m *harness) {
	t.Helper()
	engine, err := status.NewEngine(m.cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.poller.captureWait.Wait()
	m.poller = New(Dependencies{Store: m.store, TMux: m.tmux, Engine: engine, Hooks: m.hooks, Git: m.gitDrv}, OptionsFromConfig(m.cfg))
}

// paneWithout waits for text to leave the pane, then for the pane to
// settle.
func paneWithout(t *testing.T, m *harness, sessionID, text string) string {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		pane, err := m.tmux.CapturePane(sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(ansi.Strip(pane), text) {
			return settledPane(t, m, sessionID)
		}
		if time.Now().After(deadline) {
			t.Fatalf("pane still shows %q:\n%s", text, ansi.Strip(pane))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A read caught part way through a redraw can leave the caret at the end
// of the hint, and the watch on a paste can remember that hint's row as the
// row the paste landed on. Where the hint rule reads the composer, that
// remembered row holds nothing back, or the queue would wait for as long
// as the hint shows.
func TestInboxDeliversIntoAnEmptyComposerWhoseHintRowWasRemembered(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, composerFrame{"codex", "0.167.0"}.replay("composer-empty"))
	sender := senderSession(t, m)
	pane := settledPane(t, m, sess.ID, "Ask Codex")
	composer, err := m.poller.readComposer(sess)
	if err != nil {
		t.Fatal(err)
	}
	if !composer.caretOnHead || !strings.HasPrefix(composer.head, "Ask Codex") {
		t.Fatalf("the caret is not on the hint row: %+v", composer)
	}
	m.poller.unsentPastes[sess.ID] = composer.head
	id := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
		t.Fatalf("maybeDeliverInbox: %v", err)
	}
	if state := messageStatus(t, m, sender, id); state.State != "delivered" {
		t.Fatalf("a remembered hint row held a message to an empty composer: %q", sessioncmd.FormatMessageState(state))
	}
}
