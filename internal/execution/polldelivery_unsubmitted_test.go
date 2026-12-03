package execution

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/sessioncmd"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
	"github.com/YoanWai/agent-manager/internal/tmux"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"
)

// leftUnsent reports a send that ended with its paste still in the
// composer, recorded unsubmitted for its sender. The Enters may run out or
// the send's time budget may, and its sender sees the same either way.
func leftUnsent(err error) bool {
	return err != nil && strings.Contains(err.Error(), "unsent in its prompt")
}

// One cursor key moves Claude Code's caret from the end of a collapsed
// paste to its start, where no text sits before the caret. The submit check
// still reads that composer as holding the paste, with a status line and
// the mode footer under it or without them, and presses Enter again.
func TestInboxPressesEnterAgainOnAPasteWithTheCaretAtItsStart(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, tool := range []string{"claude-statusline", "claude-plain"} {
		t.Run(tool, func(t *testing.T) {
			m := buildModel(t)
			sess := spawnedSession(t, m, tool)
			sender := senderSession(t, m)
			// The empty composer shows a hint after its caret, with a status
			// line under it or not. Neither is a draft before the first
			// message, nor the paste still there after it.
			for _, body := range []string{"rebase on main\nthen run the suite", "then open the pull request"} {
				id := sendFrom(t, m, sender, sess.ID, body)
				pane := settledPane(t, m, sess.ID, "Try ")
				if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
					t.Fatalf("maybeDeliverInbox: %v", err)
				}
				if state := messageStatus(t, m, sender, id); state.State != "delivered" {
					t.Fatalf("a message the second Enter submitted reads %q", sessioncmd.FormatMessageState(state))
				}
				if after := composerHoldsPaste(t, m, sess.ID); after != "" {
					t.Fatalf("a message recorded as delivered sits in the composer:\n%s", after)
				}
			}
		})
	}
}

// A paste still in the composer after every Enter reached the prompt but
// not the agent. Its sender is told so, and it is never pasted a second
// time.
func TestInboxRecordsAClaudePasteNoEnterSubmittedAsUnsubmitted(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, "claude-stranded")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "Try ")

	_, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true)
	if !leftUnsent(err) {
		t.Fatalf("a paste no Enter submitted reported %v", err)
	}
	state := messageStatus(t, m, sender, id)
	if state.State != "unsubmitted" || state.DeliveredAt != "" || !strings.Contains(state.Reason, "still there unsent") {
		t.Fatalf("a paste no Enter submitted reads %q", sessioncmd.FormatMessageState(state))
	}
	if composerHoldsPaste(t, m, sess.ID) == "" {
		t.Fatal("fixture no longer reproduces the hazard: the paste must stay in the composer")
	}
	if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
		t.Fatalf("a second pass delivered %v, %v", delivered, err)
	}
	if queued, _ := m.store.QueuedCount(sess.ID); queued != 0 {
		t.Fatal("an unsubmitted paste was left to be typed again")
	}
}

// The unsent paste is left with the caret at its start, which reads as an
// empty composer. A later message pasted there would be submitted together
// with it by one Enter, so the queue waits until the composer changes.
func TestInboxHoldsTheQueueBehindAnUnsubmittedPaste(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, "claude-stranded")
	sender := senderSession(t, m)
	sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "Try ")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); !leftUnsent(err) {
		t.Fatalf("a paste no Enter submitted reported %v", err)
	}

	next := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	pane = settledPane(t, m, sess.ID, "[Pasted text")
	if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
		t.Fatalf("a pass over an unsent paste delivered %v, %v", delivered, err)
	}
	if state := messageStatus(t, m, sender, next); state.State != "queued" {
		t.Fatalf("a message behind an unsent paste reads %q", sessioncmd.FormatMessageState(state))
	}

	if err := m.tmux.SendKeys(sess.ID, "C-c"); err != nil {
		t.Fatal(err)
	}
	pane = settledPane(t, m, sess.ID, "Try ")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); !leftUnsent(err) {
		t.Fatalf("a paste into the cleared composer reported %v", err)
	}
	if state := messageStatus(t, m, sender, next); state.State != "unsubmitted" {
		t.Fatalf("a message was not typed once the composer was cleared: %q", sessioncmd.FormatMessageState(state))
	}
}

// A send that runs out of time while its paste sits in the composer did
// reach the prompt. Telling its sender it never did invites a second copy.
func TestInboxRecordsAPasteLeftAtTheDeadlineAsUnsubmitted(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, "stuck-tool")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "❯")

	// Long enough for the paste to land, shorter than the three Enters.
	budget := automaticDeliveryTimeout
	automaticDeliveryTimeout = 2 * time.Second
	t.Cleanup(func() { automaticDeliveryTimeout = budget })

	_, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true)
	if err == nil || errors.Is(err, tmux.ErrUnsubmitted) {
		t.Fatalf("fixture no longer reproduces the hazard: the send must run out of time, got %v", err)
	}
	if state := messageStatus(t, m, sender, id); state.State != "unsubmitted" {
		t.Fatalf("a paste left in the composer at the deadline reads %q", sessioncmd.FormatMessageState(state))
	}
}

// A launch input that runs out of time with its paste in the composer is
// held behind like any unsent paste, so the next message is not pasted onto
// it once the caret sits at its start.
func TestInboxHoldsTheQueueBehindALaunchInputLeftAtTheDeadline(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sendMode := m.cfg.Tools["claude-stranded"]
	sendMode.PromptMode = "send"
	m.cfg.Tools["claude-stranded"] = sendMode
	if err := m.spawnSession("claude-stranded", "worker", t.TempDir(), "", "rebase on main\n\nthen run the suite", false, false); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	sess, err := m.store.Get(m.sessionRows()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	pane := settledPane(t, m, sess.ID, "Try ")

	// Long enough for the paste to land, shorter than the three Enters.
	budget := automaticDeliveryTimeout
	automaticDeliveryTimeout = 2 * time.Second
	t.Cleanup(func() { automaticDeliveryTimeout = budget })
	if _, err := m.poller.maybeSendPendingInput(sess, pane, true); err == nil || errors.Is(err, tmux.ErrUnsubmitted) {
		t.Fatalf("fixture no longer reproduces the hazard: the send must run out of time, got %v", err)
	}
	automaticDeliveryTimeout = budget

	sender := senderSession(t, m)
	next := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	pane = settledPane(t, m, sess.ID, "[Pasted text")
	if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
		t.Fatalf("a pass over an unsent launch input delivered %v, %v", delivered, err)
	}
	if state := messageStatus(t, m, sender, next); state.State != "queued" {
		t.Fatalf("a message behind an unsent launch input reads %q", sessioncmd.FormatMessageState(state))
	}
}

// psmux reads the pane and the caret in two calls, so a caret can fall
// outside the captured rows. That read saw no composer, and it must not
// release the hold behind an unsent paste.
func TestInboxKeepsTheHoldWhenTheCaretIsOffTheCapturedRows(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := spawnedSession(t, m, "claude-stranded")
	sender := senderSession(t, m)
	sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "Try ")
	if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); !leftUnsent(err) {
		t.Fatalf("a paste no Enter submitted reported %v", err)
	}

	next := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	if !m.poller.composerOccupied(sess, composerRead{caretOffPane: true}) {
		t.Fatal("a read with the caret off the captured rows let the queue through")
	}
	pane = settledPane(t, m, sess.ID, "[Pasted text")
	if delivered, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); delivered || err != nil {
		t.Fatalf("the hold was released by a read that saw no composer: %v, %v", delivered, err)
	}
	if state := messageStatus(t, m, sender, next); state.State != "queued" {
		t.Fatalf("a message behind an unsent paste reads %q", sessioncmd.FormatMessageState(state))
	}
}

// A row that only looks like a draft is told from the paste by what the
// composer read with the paste on it.
func TestComposerHoldsAPasteOnlyOnTheRowItLandedOn(t *testing.T) {
	paste := "[Pasted text #1 +6 lines]"
	cases := []struct {
		name     string
		composer composerRead
		paste    string
		want     bool
	}{
		{"caret at the start of the paste", composerRead{head: paste, caretOnHead: true}, paste, true},
		{"hint in an empty composer", composerRead{head: `Try "write a test for <filepath>"`, caretOnHead: true}, paste, false},
		{"empty composer", composerRead{caretOnHead: true}, paste, false},
		{"caret below a prompt echo of the same text", composerRead{head: paste}, paste, false},
		{"no paste seen", composerRead{caretOnHead: true}, "", false},
	}
	for _, test := range cases {
		if got := test.composer.holds(test.paste); got != test.want {
			t.Errorf("%s: holds = %v, want %v", test.name, got, test.want)
		}
	}
}

// A send follows its paste from the read that shows it to the read that
// shows the composer empty. A read whose caret is off the captured rows saw
// neither, and leaves the paste where the last read found it.
func TestPasteWatchKeepsItsLastReadWhenTheCaretIsOffTheCapturedRows(t *testing.T) {
	paste := "[Pasted text #1 +6 lines]"
	watch := &pasteWatch{}
	steps := []struct {
		name     string
		composer composerRead
		held     bool
	}{
		{"empty before the paste", composerRead{caretOnHead: true}, false},
		{"caret off the rows before the paste", composerRead{caretOffPane: true}, false},
		{"paste with the caret after it", composerRead{typed: true, head: paste, caretOnHead: true}, true},
		{"caret moved to its start", composerRead{head: paste, caretOnHead: true}, true},
		{"caret off the rows", composerRead{caretOffPane: true}, true},
		{"composer emptied", composerRead{caretOnHead: true}, false},
		{"caret off the rows after it emptied", composerRead{caretOffPane: true}, false},
	}
	for _, step := range steps {
		if held := watch.see(step.composer); held != step.held {
			t.Fatalf("%s: held = %v, want %v", step.name, held, step.held)
		}
	}
	if watch.landed != paste {
		t.Fatalf("the watch remembers %q as the row the paste landed on", watch.landed)
	}
}

// senderSession is a session of its own, the sender message-status answers
// to.
func senderSession(t *testing.T, m *harness) string {
	t.Helper()
	sender := store.Session{ID: uuid.NewString()[:8], Name: "payments-fix", Tool: "claude", Cwd: t.TempDir(), Status: status.Idle, CreatedAt: time.Now()}
	if err := m.store.CreateSession(sender); err != nil {
		t.Fatal(err)
	}
	return sender.ID
}

func sendFrom(t *testing.T, m *harness, senderID, targetID, body string) int64 {
	t.Helper()
	id, err := m.store.Enqueue(store.InboxMessage{
		SessionID:   targetID,
		SenderID:    senderID,
		SenderName:  "payments-fix",
		Body:        body,
		Fingerprint: body,
		SentAt:      time.Now(),
	}, store.DefaultInboxLimits)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	return id
}

// messageStatus is what `agent-manager message-status` reports to a
// message's sender.
func messageStatus(t *testing.T, m *harness, senderID string, id int64) sessioncmd.MessageState {
	t.Helper()
	backend, err := sessioncmd.BorrowBackend(sessioncmd.Runtime{Config: m.cfg, Store: m.store, Driver: m.tmux, Hooks: m.hooks, Snapshot: m.store.SetSnapshot})
	if err != nil {
		t.Fatal(err)
	}
	state, err := sessioncmd.NewSessionsWithBackend(backend, sessioncmd.CLIVocabulary()).MessageStatus(senderID, id)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// composerHoldsPaste returns the pane while a collapsed paste is on it.
func composerHoldsPaste(t *testing.T, m *harness, sessionID string) string {
	t.Helper()
	pane, err := m.tmux.CapturePane(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if clean := ansi.Strip(pane); strings.Contains(clean, "[Pasted text") {
		return clean
	}
	return ""
}
