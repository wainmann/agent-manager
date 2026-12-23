package execution

import (
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestUnseenTurnTracksCodex0179FinalReply(t *testing.T) {
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	engine, err := status.NewEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	poller := &Runner{engine: engine, turnMarks: map[string]turnMark{}}
	sess := store.Session{ID: "sess-1", Tool: "codex", Status: status.Idle}
	frame := func(reply string) string {
		return "› run checks\n• Ran make test\n▸ Worked for 39s • 13:55\n• " + reply + "\n" +
			"────────────────────────────────────────────────────────────────────────────────\n" +
			"› Ask Codex to do anything\n" +
			"────────────────────────────────────────────────────────────────────────────────\n" +
			"  GPT-6-Luna low · /workspace/demo\n  codex-demo · ready"
	}
	first := map[string]turnMark{}
	if poller.unseenTurn(sess, frame("All checks passed."), 80, status.Idle, first) {
		t.Fatal("first poll cannot be an unseen turn")
	}
	poller.turnMarks = first
	second := map[string]turnMark{}
	if !poller.unseenTurn(sess, frame("One check failed."), 80, status.Idle, second) {
		t.Fatal("changed final reply should be an unseen turn")
	}
}

// A flag already shows waiting, so a question asked by a turn no poll saw
// would never be announced unless the turn itself ends the flag.
func TestUnseenTurnEndsAFlagWhenItEndsOnAQuestion(t *testing.T) {
	cfg, err := config.Default()
	testenv.Must(t, err)
	engine, err := status.NewEngine(cfg)
	testenv.Must(t, err)
	frame := func(prompt, reply string) string {
		return "❯ " + prompt + "\n\n● " + reply + "\n\n✻ Worked for 3s\n\n" +
			"────────────────────────\n❯ \n────────────────────────\n"
	}
	before, after := frame("run checks", "All checks passed."), frame("clean up", "Should I delete dist?")
	for _, flagged := range []bool{true, false} {
		sess := store.Session{ID: "sess-1", Tool: "claude", Status: status.Idle, Flagged: flagged}
		poller := &Runner{engine: engine, turnMarks: map[string]turnMark{}}
		poller.unseenTurn(sess, before, 80, status.Idle, poller.turnMarks)
		if poller.unseenTurn(sess, before, 80, status.Waiting, map[string]turnMark{}) {
			t.Fatalf("flagged=%v: a dialog over the same turn is no new turn", flagged)
		}
		if got := poller.unseenTurn(sess, after, 80, status.Waiting, map[string]turnMark{}); got != flagged {
			t.Fatalf("flagged=%v: a new turn ending on a question reads unseen=%v", flagged, got)
		}
	}
}
