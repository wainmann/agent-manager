package sessioncmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/delivery"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

// The user's quick bar on another machine types into the pane at once, as
// the local one does: nothing is queued, and a repeat goes in again.
func TestTypeSubmitsThePromptInThePaneAtOnce(t *testing.T) {
	h := newSessionHarness(t)
	if err := h.store.SetAcked(h.caller.ID, true); err != nil {
		t.Fatalf("SetAcked: %v", err)
	}
	typed, err := h.sessions.Type("", h.caller.ID, "echo typed-$((40+2))")
	if err != nil {
		t.Fatalf("Type: %v", err)
	}
	if typed.ID != h.caller.ID || !typed.Running {
		t.Fatalf("typed row = %+v", typed)
	}
	waitForSessionOutput(t, h.sessions, "", h.caller.ID, "typed-42")
	if queued, err := h.store.QueuedCount(h.caller.ID); err != nil || queued != 0 {
		t.Fatalf("Type queued %d messages (%v)", queued, err)
	}
	row, err := h.store.Get(h.caller.ID)
	if err != nil || row.Acked || row.LastPrompt != "echo typed-$((40+2))" {
		t.Fatalf("row after Type = acked %v prompt %q (%v)", row.Acked, row.LastPrompt, err)
	}
	if _, err := h.sessions.Type("", h.caller.ID, "echo typed-$((40+2))"); err != nil {
		t.Fatalf("the same prompt again: %v", err)
	}
}

func TestTypeRefusesACallingSessionAndAnUnreachableTarget(t *testing.T) {
	h := newSessionHarness(t)
	worker := h.addSessionRow(t, "worker")
	if _, err := h.sessions.Type(worker, h.caller.ID, "hi"); err == nil || !strings.Contains(err.Error(), "send_session") {
		t.Fatalf("Type from a session = %v, want it pointed at send", err)
	}
	if _, err := h.sessions.Type("", h.caller.ID, "  "); err == nil || err.Error() != "prompt cannot be empty" {
		t.Fatalf("an empty prompt = %v", err)
	}
	if _, err := h.sessions.Type("", worker, "hi"); err == nil || !strings.Contains(err.Error(), "is not running") {
		t.Fatalf("a session with no pane = %v", err)
	}
	terminal, err := h.terminals.Create("", CreateTerminalOptions{})
	if err != nil {
		t.Fatalf("Create terminal: %v", err)
	}
	if _, err := h.sessions.Type("", terminal.ID, "ls"); err == nil || !strings.Contains(err.Error(), "is a terminal, not an agent") {
		t.Fatalf("Type at a terminal = %v", err)
	}
}

func TestTypeSlashOutcomes(t *testing.T) {
	h := newSessionHarness(t)
	_ = h.store.UpdateTool(h.caller.ID, "opencode")
	check := func(p string, phase tmux.SendPhase, se error, unc bool, want string) {
		_ = h.store.SetAcked(h.caller.ID, true)
		target, _ := h.store.Get(h.caller.ID)
		_, err := (&runtime{cfg: config.Config{Tools: map[string]config.Tool{"opencode": {SlashCommandMenu: true}}}, words: CLIVocabulary(), store: h.store, driver: h.driver}).typePrompt(target, p, func(ctx context.Context, _ delivery.Driver, _ *status.Engine, _ string, _ config.Tool, _, _ string, _ func() (bool, error)) (tmux.SendResult, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Fatalf("%s: expected send context to carry a deadline", p)
			}
			return tmux.SendResult{Phase: phase}, se
		})
		var mh *MayHaveReachedError
		if got, _ := h.store.Get(h.caller.ID); (se != nil) != (err != nil) || errors.As(err, &mh) != unc || got.Acked != (want == "") || got.LastPrompt != want {
			t.Fatalf("%s: err=%v got=%+v", p, err, got)
		}
	}
	check("/init", tmux.SendPhaseNotStarted, errors.New("refused"), false, "")
	check("/compact", tmux.SendPhaseSubmitted, errors.New("rewritten"), true, "")
	check("/sessions", tmux.SendPhaseSubmitted, nil, false, "/sessions")
}
