package execution

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/sessioncmd"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// A UserPromptSubmit hook that takes longer than the submit check leaves the
// composer empty while it runs, so the check sees the paste leave. Claude
// Code puts a prompt the hook blocks back into the composer and fires no
// hook event after it. The message must never read delivered, and the
// session must come back to rest instead of reading working for good.
func TestInboxRecordsAMessageASlowSubmitHookBlocksAsUnsubmitted(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := restingHookedSession(t, m, "claude-slow-hook")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "BLOCKME rebase on main\nthen run the suite")

	seen := pollMessage(t, m, sess.ID, sender, id, "unsubmitted")
	if !slices.Contains(seen, "submitted") {
		t.Fatalf("fixture no longer reproduces the hazard: the check must outlast the submit check, states seen %v", seen)
	}
	if slices.Contains(seen, "delivered") {
		t.Fatalf("a message a hook blocked read delivered on the way, states seen %v", seen)
	}
	state := messageStatus(t, m, sender, id)
	if state.DeliveredAt != "" || !strings.Contains(state.Reason, "never start a turn") {
		t.Fatalf("a message a hook blocked reads %q", sessioncmd.FormatMessageState(state))
	}
	if composerHoldsPaste(t, m, sess.ID) == "" {
		t.Fatal("fixture no longer reproduces the hazard: the blocked paste must be back in the composer")
	}
	assertSessionAtRest(t, m, sess.ID)
}

// The same block, reported by a manager started while the message waited on
// its turn, as after a restart: the wait lives in the store, not in the
// manager that typed the message in.
func TestInboxSettlesABlockedMessageAcrossAManagerRestart(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := restingHookedSession(t, m, "claude-slow-hook")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "BLOCKME rebase on main\nthen run the suite")

	pollMessage(t, m, sess.ID, sender, id, "submitted")
	m.poller = New(Dependencies{Store: m.store, TMux: m.tmux, Engine: m.poller.engine, Hooks: m.hooks, Git: m.gitDrv}, OptionsFromConfig(m.cfg))
	if seen := pollMessage(t, m, sess.ID, sender, id, "unsubmitted"); slices.Contains(seen, "delivered") || slices.Contains(seen, "dropped") {
		t.Fatalf("the restarted manager settled a blocked message through %v", seen)
	}
	assertSessionAtRest(t, m, sess.ID)
}

// A fast hook puts the paste back before the submit check sees it leave. The
// paste is retried, refused each time, and recorded unsubmitted.
func TestInboxRecordsAMessageAFastSubmitHookBlocksAsUnsubmitted(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := restingHookedSession(t, m, "claude-fast-hook")
	sender := senderSession(t, m)
	id := sendFrom(t, m, sender, sess.ID, "BLOCKME rebase on main\nthen run the suite")

	if seen := pollMessage(t, m, sess.ID, sender, id, "unsubmitted"); slices.Contains(seen, "delivered") {
		t.Fatalf("a message a hook blocked read delivered on the way, states seen %v", seen)
	}
	if composerHoldsPaste(t, m, sess.ID) == "" {
		t.Fatal("fixture no longer reproduces the hazard: the blocked paste must be back in the composer")
	}
	assertSessionAtRest(t, m, sess.ID)
}

// A slow hook that lets the prompt through reads submitted while it checks
// and delivered once the turn reports, stamped with the time it was sent.
func TestInboxDeliversAMessageASlowSubmitHookPasses(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := restingHookedSession(t, m, "claude-slow-hook")
	sender := senderSession(t, m)
	before := time.Now()
	id := sendFrom(t, m, sender, sess.ID, "rebase on main\nthen run the suite")

	seen := pollMessage(t, m, sess.ID, sender, id, "delivered")
	if !slices.Contains(seen, "submitted") {
		t.Fatalf("fixture no longer reproduces the case: the check must outlast the submit check, states seen %v", seen)
	}
	msg, err := m.store.Message(id, sender)
	if err != nil {
		t.Fatal(err)
	}
	if !msg.DeliveredAt.Equal(msg.SubmittedAt) || msg.DeliveredAt.Before(before) {
		t.Fatalf("delivered at %s, sent with Enter at %s", msg.DeliveredAt, msg.SubmittedAt)
	}
	settledPane(t, m, sess.ID, "Reply from stand-in.")
	pollSession(t, m, sess.ID, status.Finished)
}

// Once the person clears a blocked paste the session is at rest with an
// empty composer, and the next message goes in and is delivered.
func TestInboxDeliversTheNextMessageOnceABlockedPasteIsCleared(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := buildModel(t)
	sess := restingHookedSession(t, m, "claude-slow-hook")
	sender := senderSession(t, m)
	blocked := sendFrom(t, m, sender, sess.ID, "BLOCKME rebase on main\nthen run the suite")
	pollMessage(t, m, sess.ID, sender, blocked, "unsubmitted")

	next := sendFrom(t, m, sender, sess.ID, "then open the pull request")
	for range 5 {
		m.applyCmd(t, m.refreshCmd())
	}
	if state := messageStatus(t, m, sender, next); state.State != "queued" {
		t.Fatalf("a message behind the blocked paste reads %q", sessioncmd.FormatMessageState(state))
	}

	if err := m.tmux.SendKeys(sess.ID, "C-c"); err != nil {
		t.Fatal(err)
	}
	if seen := pollMessage(t, m, sess.ID, sender, next, "delivered"); !slices.Contains(seen, "submitted") {
		t.Fatalf("the next message settled through %v", seen)
	}
	pollSession(t, m, sess.ID, status.Finished)
}

// restingHookedSession starts a hooked Claude Code stand-in and polls until
// the manager reads it at rest with its first frame drawn.
func restingHookedSession(t *testing.T, m *harness, tool string) store.Session {
	t.Helper()
	sess := spawnedSession(t, m, tool)
	settledPane(t, m, sess.ID, "Claude Code v2.1.335")
	pollSession(t, m, sess.ID, status.Idle)
	return sess
}

// pollMessage drives the poll loop until a message reads want, and returns
// every state its sender could have read on the way. A pass that leaves a
// message unsent ends on the notice the status bar shows, and any other
// failure fails the test.
func pollMessage(t *testing.T, m *harness, sessionID, senderID string, id int64, want string) []string {
	t.Helper()
	var seen []string
	deadline := time.Now().Add(60 * time.Second)
	for {
		state := messageStatus(t, m, senderID, id).State
		if len(seen) == 0 || seen[len(seen)-1] != state {
			seen = append(seen, state)
		}
		if state == want {
			return seen
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("message %d never read %s, states seen %v\n%s", id, want, seen, inboxStall(t, m, sessionID))
		}
		m.poller.SetInput(false, "")
		if err := m.poller.Step().Err; err != nil && !strings.Contains(err.Error(), "never started a turn") && !strings.Contains(err.Error(), "unsent in its prompt") {
			t.Fatalf("poll: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// pollSession drives the poll loop until the stored status, the one the
// list shows, reads want.
func pollSession(t *testing.T, m *harness, id, want string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		m.applyCmd(t, m.refreshCmd())
		got, err := m.store.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == want {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("session reads %s, want %s", got.Status, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// assertSessionAtRest polls until the stored status is one a message may
// land on.
func assertSessionAtRest(t *testing.T, m *harness, id string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		m.applyCmd(t, m.refreshCmd())
		got, err := m.store.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if inboxDeliverable(got.Status) {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("session stayed %s after a blocked prompt", got.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
