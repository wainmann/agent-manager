package dialogs

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func typeInto(p *Palette, text string) {
	for _, r := range text {
		p.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func titles(items []PaletteItem) []string {
	var out []string
	for _, item := range items {
		out = append(out, item.Title)
	}
	return out
}

func TestPaletteRanksWordStartsAheadOfScatteredLetters(t *testing.T) {
	items := []PaletteItem{
		{ID: "a", Title: "Kill every live session in view"},
		{ID: "b", Title: "Rename the session, edit the group"},
		{ID: "c", Title: "Restart the session on an empty context"},
	}
	p := NewPalette(items, nil)
	typeInto(&p, "ren")
	if got := titles(p.Matches()); len(got) == 0 || got[0] != "Rename the session, edit the group" {
		t.Fatalf("matches %v, want rename first", got)
	}
	typeInto(&p, "zz")
	if got := p.Matches(); len(got) != 0 {
		t.Fatalf("matches %v for a query nothing holds", titles(got))
	}
}

func TestPaletteWordsMatchInAnyOrder(t *testing.T) {
	if _, ok := FuzzyScore("group rename", "Rename the session, edit the group"); !ok {
		t.Fatal("words given out of order did not match")
	}
	if _, ok := FuzzyScore("rename zebra", "Rename the session"); ok {
		t.Fatal("a word the text lacks still matched")
	}
}

func TestPaletteRecentItemsLeadAnEmptyQuery(t *testing.T) {
	items := []PaletteItem{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}, {ID: "c", Title: "C"}}
	p := NewPalette(items, []string{"c", "b"})
	if got := titles(p.Matches()); got[0] != "C" || got[1] != "B" || got[2] != "A" {
		t.Fatalf("order %v, want the recent C and B first", got)
	}
}

func TestPaletteCursorWrapsAndEnterRuns(t *testing.T) {
	p := NewPalette([]PaletteItem{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}}, nil)
	p.Key(tea.KeyMsg{Type: tea.KeyUp})
	if item, _ := p.Selected(); item.ID != "b" {
		t.Fatalf("up from the top chose %q, want it to wrap to b", item.ID)
	}
	if action, _ := p.Key(tea.KeyMsg{Type: tea.KeyEnter}); action != PaletteRun {
		t.Fatal("enter did not run the item")
	}
	if action, _ := p.Key(tea.KeyMsg{Type: tea.KeyEsc}); action != PaletteCancel {
		t.Fatal("esc did not close")
	}
}

func TestPaletteMatchesWordStartsNotScatteredLetters(t *testing.T) {
	for _, c := range []struct {
		query, text string
		want        bool
	}{
		{"ren", "Rename the session", true},
		{"ren", "Kill every live session in view", false},
		{"nwa", "Next agent waiting on you", true},
		{"cand", "candidate-reachouts", true},
		{"cr", "candidate-reachouts", true},
		{"gs2r", "gem-sim2real", false},
		{"gsim", "gem-sim2real", true},
		{"ssh", "New SSH connection", true},
	} {
		if _, ok := FuzzyScore(c.query, c.text); ok != c.want {
			t.Errorf("%q in %q: matched=%v, want %v", c.query, c.text, ok, c.want)
		}
	}
}
