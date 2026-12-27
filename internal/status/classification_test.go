package status

import (
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
)

// TypingHold is what the poller reads before typing a queued message in,
// so each branch is pinned here where the rules live: no readable input
// region holds, a working or dialog rule holds, and a resting prompt takes
// the text.
func TestTypingHold(t *testing.T) {
	cfg := config.Config{
		CLIs: map[string]config.CLI{
			"claude": {
				Command:        "claude",
				DefaultStatus:  "idle",
				ActivityCutoff: `(?m)^> `,
				Rules: []config.Rule{
					{State: "working", Pattern: "esc to interrupt"},
					{State: "waiting", Pattern: `(?m)^ ❯ 1\.`},
					{State: "errored", Pattern: "(?i)^error:"},
				},
			},
		},
	}
	engine, err := NewEngine(cfg)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	cases := []struct {
		name string
		pane string
		want string
	}{
		{"no input line drawn yet", "starting up...", Working},
		{"mid-turn spinner", "thinking... (esc to interrupt)\n> ", Working},
		{"dialog replaced input line", "Do you want to proceed?\n ❯ 1. Yes\n   2. No", Waiting},
		{"dialog on screen", "Do you want to proceed?\n ❯ 1. Yes\n   2. No\n> ", Waiting},
		{"resting prompt takes the text", "all done here\n> ", ""},
		{"errored is not a hold", "Error: something broke\n> ", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := engine.TypingHold("claude", testCase.pane); got != testCase.want {
				t.Fatalf("TypingHold(%q) = %q, want %q", testCase.pane, got, testCase.want)
			}
		})
	}
}

// A dialog box drawn over the transcript waits on the user, and its rows
// are read before the turn's when the turn's end comes directly under the
// box. Its rows are read from the box's left wall, a box no rule reads
// leaves the turn's own rows to decide, and controls above a border are a
// dialog only when the row above them closes the box: a reply that prints
// them has no such row, and a reply that prints the whole box has its
// footer below it, set apart by a blank row.
func TestDialogBoxIsReadWhereverItSits(t *testing.T) {
	engine, err := NewEngine(config.Config{CLIs: map[string]config.CLI{"boxed": {
		Command:        "boxed",
		DefaultStatus:  "idle",
		ActivityCutoff: `(?m)^> `,
		TurnEnd:        `^\s*◇ .+ in \d+s • `,
		DialogBox:      `[╭╰][^\n]*?─{8,}[╮╯]`,
		Rules: []config.Rule{
			{State: "working", Pattern: `(?m)^[ \t]*Running(?: \d+[smh])+\.\.\.`},
			{State: "waiting", Pattern: `(?m)^│ enter confirm • esc cancel ?│`},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	footer := "\n> Ready\n :::\n :::\n"
	body := "  reply text showing through│ Rename this session?       │ panel at the right\n" +
		"                        │ enter confirm • esc cancel │\n"
	box := "  old row showing through╭────────────────────────────╮ sidebar at the right\n" + body +
		"                        ╰────────────────────────────╯\n"
	printed := "   ╭──────────╮\n   │ tally │\n   ╰──────────╯\n"
	for name, tc := range map[string]struct{ pane, want string }{
		"box above the turn's end":    {"  old reply\n" + box + "  ◇ Model in 9s • 10:00 ──────────\n" + footer, Waiting},
		"box across the turn's end":   {"  ◇ Model in 9s • 10:00 ────╭────────────────────────────╮\n" + body + "                        ╰────────────────────────────╯\n" + footer, Waiting},
		"a box no rule reads":         {"  ◇ Model in 9s • 10:00 ──────────\n" + printed + "   Running 3s...\n" + footer, Working},
		"a box printed in a reply":    {printed + "  ◇ Model in 9s • 10:00 ──────────\n" + footer, Finished},
		"controls a reply printed":    {"   │ tally │\n   │ enter confirm • esc cancel │\n   ╰────────────────────────────╯\n  ◇ Model in 9s • 10:00 ──────────\n" + footer, Finished},
		"a whole box a reply printed": {box + "\n  ◇ Model in 9s • 10:00 ──────────\n" + footer, Finished},
		"a joined emoji by the wall": {
			"  old reply\n  old row showing through╭────────────────────────────╮ sidebar at the right\n" +
				"  reply text showing through│ Rename this session?       │ panel at the right\n" +
				"                 I ❤️ it│ enter confirm • esc cancel │\n" +
				"                        ╰────────────────────────────╯\n  ◇ Model in 9s • 10:00 ──────────\n" + footer, Waiting},
		"controls beside no top border": {"   │ Rename this session?       │\n   │ enter confirm • esc cancel │\n   ╰────────────────────────────╯\n" + footer, Idle},
	} {
		if got, _ := engine.Match("boxed", tc.pane); got != tc.want {
			t.Errorf("%s: Match = %q want %q", name, got, tc.want)
		}
	}
}
