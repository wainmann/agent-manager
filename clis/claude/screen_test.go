package claude

import (
	"testing"

	"github.com/YoanWai/agent-manager/internal/status"
)

// Claude blinks the bullet of a step that is still running: its off frame
// paints the bullet cell blank, which reads as a previous turn's message
// being the newest one. Rows as captured with capture-pane -e from Claude
// Code v2.1.282 on 2026-09-25.
func TestPlainRestoresClaudesBlinkedBullet(t *testing.T) {
	engine := engine(t)
	pane := func(bullet string) string {
		return "\x1b[38;5;231m\x1b[49m⏺\x1b[39m Tea, good choice.\n" +
			"\n" +
			"\x1b[38;5;246m✻\x1b[39m \x1b[38;5;246mWorked for 3s · done 1:41 AM\x1b[39m\n" +
			"\n" +
			"\x1b[38;5;239m\x1b[48;5;237m❯ \x1b[38;5;231mUse the Bash tool to run python3 -c \"import time; time.sleep(20)\" in the foreground, then reply with one short sentence.\x1b[39m\n" +
			"\n" +
			"\x1b[38;5;246m\x1b[49m" + bullet + "\x1b[39m Sleeping 20 seconds via python\n" +
			"\x1b[38;5;246m  ⎿  $ python3 -c \"import time; time.sleep(20)\"\x1b[39m\n" +
			"\n" +
			"\x1b[38;5;174m✶\x1b[39m \x1b[38;5;216mFrosting…\x1b[38;5;174m \x1b[38;5;246m(2s · ↓\x1b[39m \x1b[38;5;246m23 tokens)\x1b[39m\n" +
			"\x1b[38;5;244m────────────\n" +
			"\x1b[38;5;246m❯\u00a0\x1b[39m"
	}
	lit, blinked := engine.Plain("claude", pane("⏺")), engine.Plain("claude", pane(" "))
	if blinked != lit {
		t.Fatalf("blinked frame reads\n%s\nwant the lit frame\n%s", blinked, lit)
	}
	quote, anchored, _ := engine.LastMessage("claude", blinked)
	if want := `Sleeping 20 seconds via python ⎿  $ python3 -c "import time; time.sleep(20)"`; !anchored || quote != want {
		t.Fatalf("quote = %q anchored=%v, want %q", quote, anchored, want)
	}
	if text, _, _ := engine.FullTurnText("claude", blinked); text != "⏺ Sleeping 20 seconds via python" {
		t.Fatalf("copied text = %q, want the running step", text)
	}
}

// A plugin's band above the prompt can open on the bullet a message opens on.
// Rows as captured from Claude Code v2.1.345 on 2026-12-30: the transcript
// keeps one blank row between messages, and the band has at least two over it.
func TestPlainDropsAPluginBandThatOpensOnABullet(t *testing.T) {
	engine := engine(t)
	const (
		asked    = "❯ Is it ready?\n\n● The change is ready.\n  Shall I push it?\n\n✻ Cogitated for 4s · done 10:06 PM\n"
		started  = "❯ Run it.\n\n● Started.\n\n✻ Sautéed for 9s · done 10:08 PM\n"
		woken    = "\n● Background command \"Sleep\" completed (exit code 0)\n\n● The sleep is over.\n"
		band     = "● full  $6.62  last $1.75  7m 52s   Review  Audit  Board  Details [-]\n"
		slot     = "                                             ◐ medium · /effort\n"
		composer = "────────────\n❯ \n────────────\n  ⏵⏵ auto mode on (shift+tab to cycle)"
	)
	for _, tc := range []struct{ name, pane, state, quote string }{
		{"no band", asked + "\n\n" + composer, status.Waiting, "The change is ready. Shall I push it?"},
		{"band", asked + "\n\n" + band + "\n" + composer, status.Waiting, "The change is ready. Shall I push it?"},
		{"band over the effort badge", asked + "\n\n" + band + slot + composer, status.Waiting, "The change is ready. Shall I push it?"},
		{"band under a grown gap", asked + "\n\n\n\n\n" + band + "\n" + composer, status.Waiting, "The change is ready. Shall I push it?"},
		{"band wrapped by a narrow pane", asked + "\n\n● full  $6.62  last $1.75  7m 52s\nReview  Audit  Board  Details [-]\n\n" + composer, status.Waiting, "The change is ready. Shall I push it?"},
		{"band after a reply that asks nothing", started + "\n\n" + band + "\n" + composer, status.Finished, "Started."},
		{"new message under an older summary", started + woken + "\n\n" + composer, status.Idle, "The sleep is over."},
		{"new message over the effort badge", started + woken + "\n" + slot + composer, status.Idle, "The sleep is over."},
		{"new message over a band", started + woken + "\n\n" + band + "\n" + composer, status.Idle, "The sleep is over."},
		{"running turn over a band", started + woken + "\n\n✢ Cooking… (1s · ↓ 5 tokens)\n" + band + slot + composer, status.Working, "The sleep is over."},
	} {
		plain := engine.Plain("claude", tc.pane)
		if got, _ := engine.Match("claude", plain); got != tc.state {
			t.Errorf("%s: state = %q, want %q", tc.name, got, tc.state)
		}
		if quote, _, _ := engine.LastMessage("claude", plain); quote != tc.quote {
			t.Errorf("%s: quote = %q, want %q", tc.name, quote, tc.quote)
		}
	}
}
