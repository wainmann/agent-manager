package ui

import (
	"strings"

	"github.com/YoanWai/agent-manager/internal/keybind"
	uidialogs "github.com/YoanWai/agent-manager/internal/ui/dialogs"
	uifocus "github.com/YoanWai/agent-manager/internal/ui/focus"
	uiframe "github.com/YoanWai/agent-manager/internal/ui/frame"
	uirail "github.com/YoanWai/agent-manager/internal/ui/rail"
	uitheme "github.com/YoanWai/agent-manager/internal/ui/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// paletteMemory is what the command palette keeps between opens: the items
// run most recently, newest first, which lead the list on the next open.
type paletteMemory struct {
	recent []string
}

const paletteRecentMax = 8

// paletteSkips are the list actions the palette leaves out: moving the
// cursor, which a palette has no use for, and the palette itself.
var paletteSkips = map[string]bool{
	keybind.Up: true, keybind.Down: true, keybind.StepIn: true, keybind.StepOut: true,
	keybind.ReorderUp: true, keybind.ReorderDown: true, keybind.Open: true,
	keybind.Resize: true, keybind.Palette: true,
}

const (
	paletteAgentPrefix  = "agent:"
	paletteActionPrefix = "action:"
)

// paletteKey is whether key opens the palette now. In a focused session the
// agent keeps ctrl+k and every other key it could use; only a function key
// past f12, which no agent reads, opens the palette over it.
func (m *Model) paletteKey(msg tea.KeyMsg) bool {
	if msg.Paste || !m.paletteReachable() {
		return false
	}
	name := keybind.Normalize(msg.String())
	if !m.services.listKeys.Binding(keybind.Palette).Has(name) {
		return false
	}
	return !m.focused() || isHighFunctionKey(name)
}

// paletteReachable is whether the palette may open now: on the list in
// browse mode, or over a focused session with no card on it. A dialog, the
// review, or the list's search keeps every key it is given.
func (m *Model) paletteReachable() bool {
	if m.base != baseList {
		return false
	}
	top, onSurface := m.top()
	if !onSurface {
		return !m.rail.Busy()
	}
	_, focused := top.(*uifocus.Surface)
	return focused
}

func isHighFunctionKey(name string) bool {
	switch name {
	case "f13", "f14", "f15", "f16", "f17", "f18", "f19", "f20":
		return true
	}
	return false
}

func (m *Model) openPalette() tea.Cmd {
	m.clearErr()
	m.gens.dialog++
	m.push(uidialogs.NewPaletteSurface(paletteRoot{m}, uidialogs.NewPalette(m.paletteItems(), m.focus.palette.recent)))
	return nil
}

// paletteItems are every listed agent, then the list's actions with the key
// each already answers to.
func (m *Model) paletteItems() []uidialogs.PaletteItem {
	var items []uidialogs.PaletteItem
	for _, sess := range m.rail.ListedAgents() {
		name := sess.DisplayName
		if name == "" {
			name = sess.Name
		}
		items = append(items, uidialogs.PaletteItem{ID: paletteAgentPrefix + sess.ID, Title: name, Note: sess.Group, Status: sess.Status})
	}
	for _, action := range m.services.listKeys.Actions() {
		if paletteSkips[action.Name] {
			continue
		}
		binding := m.services.listKeys.Binding(action.Name)
		if len(binding.Keys()) == 0 {
			continue
		}
		items = append(items, uidialogs.PaletteItem{
			ID:    paletteActionPrefix + action.Name,
			Title: sentence(action.Does),
			Key:   binding.Glyph(" "),
		})
	}
	return items
}

func sentence(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// runPaletteItem opens an agent the way Enter on its row does, or runs
// an action as its key would on the list, leaving a focused session first
// so the action lands on the row that session is.
func (m *Model) runPaletteItem(item uidialogs.PaletteItem) tea.Cmd {
	m.rememberPaletteItem(item.ID)
	switch {
	case strings.HasPrefix(item.ID, paletteAgentPrefix):
		return m.openPaletteAgent(strings.TrimPrefix(item.ID, paletteAgentPrefix))
	case strings.HasPrefix(item.ID, paletteActionPrefix):
		keys := m.services.listKeys.Binding(strings.TrimPrefix(item.ID, paletteActionPrefix)).Keys()
		if len(keys) == 0 {
			return nil
		}
		press, ok := uiframe.LegendKey(keys[0].Tea())
		if !ok {
			return nil
		}
		var leave tea.Cmd
		if m.focused() {
			leave = m.leaveFocus()
		}
		_, cmd := m.handleKey(press)
		return tea.Batch(leave, cmd)
	}
	return nil
}

// openPaletteAgent selects the agent, unfolding the groups above it, and
// opens it as Enter would; a focused session hands focus straight to it.
func (m *Model) openPaletteAgent(id string) tea.Cmd {
	wasFocused := m.focused()
	if current, ok := m.selected(); ok && current.ID == id && wasFocused {
		return nil
	}
	group := ""
	for _, sess := range m.workspace.sessions {
		if sess.ID == id {
			group = sess.Group
		}
	}
	var leave tea.Cmd
	if wasFocused {
		leave = m.leaveFocus()
	}
	decision, ok := m.rail.RevealSession(id, group)
	if !ok {
		m.reportErr("that agent is not in the list")
		return leave
	}
	kind := uirail.Attach
	if wasFocused || m.enterFocuses() {
		kind = uirail.Focus
	}
	decision.Intent = uirail.Intent{Kind: kind, Target: decision.Selection}
	m.gens.foreground++
	_, cmd := m.applyRailDecision(decision)
	return tea.Batch(leave, cmd)
}

func (m *Model) rememberPaletteItem(id string) {
	recent := []string{id}
	for _, old := range m.focus.palette.recent {
		if old != id && len(recent) < paletteRecentMax {
			recent = append(recent, old)
		}
	}
	m.focus.palette.recent = recent
}

// paintPalette draws the query and a window of the matches, the cursor's
// row marked, each with its shortcut flush right.
func (m *Model) paintPalette(p *uidialogs.Palette) string {
	width := m.cardWidth()
	inner := uidialogs.CardInnerWidth(width)
	var b strings.Builder
	b.WriteString(uitheme.KeyStyle().Render(m.glyphs().PromptGlyph+" ") + uiframe.TextInputView(p.Input) + "\n\n")
	matches := p.Matches()
	if len(matches) == 0 {
		b.WriteString(uitheme.MutedStyle().Render("  nothing matches"))
	}
	start := uidialogs.PaletteWindowStart(p.Cursor(), len(matches))
	end := min(start+uidialogs.PaletteRows, len(matches))
	accent := lipgloss.NewStyle().Foreground(uitheme.ColorAccent())
	chosen := lipgloss.NewStyle().Foreground(uitheme.ColorAccent2()).Bold(true)
	for i := start; i < end; i++ {
		item := matches[i]
		marker := "  "
		title := uitheme.ValueStyle()
		if i == p.Cursor() {
			marker = accent.Render(m.glyphs().SelectionGlyph + " ")
			title = chosen
		}
		dot := "  "
		if item.Status != "" {
			dot = lipgloss.NewStyle().Foreground(statusColor(item.Status)).Render(m.glyphs().StatusGlyph(item.Status)) + " "
		}
		key := uitheme.SubtleStyle().Render(item.Key)
		room := max(inner-2-2-lipgloss.Width(key)-1, 4)
		text := title.Render(ansi.Truncate(item.Title, room, "…"))
		if item.Note != "" && lipgloss.Width(item.Title)+2 < room {
			text += uitheme.MutedStyle().Render(ansi.Truncate("  "+item.Note, room-lipgloss.Width(item.Title), "…"))
		}
		gap := max(inner-2-2-lipgloss.Width(text)-lipgloss.Width(key), 1)
		b.WriteString(marker + dot + text + strings.Repeat(" ", gap) + key)
		if i < end-1 {
			b.WriteString("\n")
		}
	}
	title := "Command"
	if sess, ok := m.selected(); ok {
		title += " · " + sess.Name
	}
	return m.CardSized(width, title, b.String(), uidialogs.PaletteHints())
}

// paletteRoot is the root as the palette card reaches it.
type paletteRoot struct{ *Model }

func (r paletteRoot) RunPaletteItem(item uidialogs.PaletteItem) tea.Cmd {
	return r.runPaletteItem(item)
}

func (r paletteRoot) PaintPalette(p *uidialogs.Palette) string { return r.paintPalette(p) }
