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

// Claude Code can leave a paste in its composer with the caret at the start
// of the placeholder, where no text sits before the caret. The submit check
// still reads that composer as holding the paste, with a status line and
// the mode footer under it or without them, and presses Enter again.
func TestInboxPressesEnterAgainOnAPasteWithTheCaretAtItsStart(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, tool := range []string{"claude-statusline", "claude-plain"} {
		t.Run(tool, func(t *testing.T) {
			m := buildModel(t)
			sess := spawnedSession(t, m, tool)
			sender, id := sendFromSession(t, m, sess.ID, "rebase on main\nthen run the suite")
			pane := settledPane(t, m, sess.ID, "Try ")

			// The empty composer under a status line is no draft, so the
			// message is not held behind it.
			if _, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true); err != nil {
				t.Fatalf("maybeDeliverInbox: %v", err)
			}
			if state := messageStatus(t, m, sender, id); state.State != "delivered" {
				t.Fatalf("a message the second Enter submitted reads %q", sessioncmd.FormatMessageState(state))
			}
			if after := composerHoldsPaste(t, m, sess.ID); after != "" {
				t.Fatalf("a message recorded as delivered sits in the composer:\n%s", after)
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
	sender, id := sendFromSession(t, m, sess.ID, "rebase on main\nthen run the suite")
	pane := settledPane(t, m, sess.ID, "Try ")

	_, err := m.poller.maybeDeliverInbox(sess, pane, status.Idle, true)
	if !errors.Is(err, tmux.ErrUnsubmitted) || !strings.Contains(err.Error(), "unsent in its prompt") {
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

// sendFromSession queues a message from a session of its own, the sender
// message-status answers to.
func sendFromSession(t *testing.T, m *harness, targetID, body string) (string, int64) {
	t.Helper()
	sender := store.Session{ID: uuid.NewString()[:8], Name: "payments-fix", Tool: "claude", Cwd: t.TempDir(), Status: status.Idle, CreatedAt: time.Now()}
	if err := m.store.CreateSession(sender); err != nil {
		t.Fatal(err)
	}
	id, err := m.store.Enqueue(store.InboxMessage{
		SessionID:   targetID,
		SenderID:    sender.ID,
		SenderName:  sender.Name,
		Body:        body,
		Fingerprint: body,
		SentAt:      time.Now(),
	}, store.DefaultInboxLimits)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	return sender.ID, id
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
