package ui

import (
	"strings"
	"testing"

	uidialogs "github.com/YoanWai/agent-manager/internal/ui/dialogs"
	tea "github.com/charmbracelet/bubbletea"
)

func typeKeys(m *Model, text string) {
	for _, r := range text {
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestCtrlKOpensThePaletteAndEnterOpensTheAgent(t *testing.T) {
	m := shotModel()
	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlK})
	palette, ok := surfaceOf[*uidialogs.PaletteSurface](m)
	if !ok {
		t.Fatal("ctrl+k did not open the palette")
	}
	if view := m.paintPalette(&palette.Palette); !strings.Contains(view, "auth-refresh") || !strings.Contains(view, "New session") {
		t.Fatalf("the palette does not list auth-refresh and the list's actions:\n%s", view)
	}
	typeKeys(m, "auth")
	before := m.gens.foreground
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if _, open := surfaceOf[*uidialogs.PaletteSurface](m); open {
		t.Fatal("the palette stayed open after enter")
	}
	if sess, _ := m.selected(); sess.Name != "auth-refresh" || m.gens.foreground == before {
		t.Fatalf("selected %q (opened=%v), want auth-refresh opened", sess.Name, m.gens.foreground != before)
	}
	if m.focus.palette.recent[0] != paletteAgentPrefix+"auth-refresh" {
		t.Fatalf("recent %v, want the agent remembered", m.focus.palette.recent)
	}
}

func TestThePaletteRunsAnActionAsItsKey(t *testing.T) {
	m := shotModel()
	m.handleKey(tea.KeyMsg{Type: tea.KeyF13})
	typeKeys(m, "search list")
	if item, _ := mustPalette(t, m).Selected(); item.ID != paletteActionPrefix+"search" {
		t.Fatalf("top match %q, want search", item.ID)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.rail.Searching() {
		t.Fatal("running search from the palette did not open the list's search")
	}
}

func TestInAFocusedAgentOnlyF13OpensThePalette(t *testing.T) {
	m := focusedModel(t)
	if m.paletteKey(tea.KeyMsg{Type: tea.KeyCtrlK}) {
		t.Fatal("ctrl+k was taken from the focused agent")
	}
	if !m.paletteKey(tea.KeyMsg{Type: tea.KeyF13}) {
		t.Fatal("f13 did not open the palette over the focused agent")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyF13})
	mustPalette(t, m)
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if _, open := surfaceOf[*uidialogs.PaletteSurface](m); open || !m.focused() {
		t.Fatalf("esc left palette=%v focused=%v, want the agent focused again", open, m.focused())
	}
}

func mustPalette(t *testing.T, m *Model) *uidialogs.PaletteSurface {
	t.Helper()
	palette, ok := surfaceOf[*uidialogs.PaletteSurface](m)
	if !ok {
		t.Fatal("the palette is not open")
	}
	return palette
}
