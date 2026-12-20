package dialogs

import (
	"github.com/YoanWai/agent-manager/internal/ui/surface"
	tea "github.com/charmbracelet/bubbletea"
)

// PaletteSurface is the command palette card: a query over every agent and
// every manager action, the way Superhuman's cmd+k works.
type PaletteSurface struct {
	Palette
	root PaletteRoot
}

// PaletteRoot runs what the palette picks and paints its card.
type PaletteRoot interface {
	RunPaletteItem(item PaletteItem) tea.Cmd
	PaintPalette(p *Palette) string
}

func NewPaletteSurface(root PaletteRoot, palette Palette) *PaletteSurface {
	return &PaletteSurface{Palette: palette, root: root}
}

// PaletteRows is how many matches the card lists at once.
const PaletteRows = 12

func (s *PaletteSurface) Key(h surface.Host, msg tea.KeyMsg) (bool, tea.Cmd) {
	action, cmd := s.Palette.Key(msg)
	switch action {
	case PaletteCancel:
		h.Pop()
		return true, nil
	case PaletteRun:
		item, _ := s.Selected()
		h.Pop()
		return true, s.root.RunPaletteItem(item)
	}
	return true, cmd
}

// Click runs the match a click lands on. Line 0 is the query and line 1
// the blank under it; the matches start on line 2, scrolled with the
// cursor.
func (s *PaletteSurface) Click(h surface.Host, line int) tea.Cmd {
	if !s.Point(PaletteWindowStart(s.Cursor(), len(s.Matches())) + line - 2) {
		return nil
	}
	item, _ := s.Selected()
	h.Pop()
	return s.root.RunPaletteItem(item)
}

func (s *PaletteSurface) Wheel(h surface.Host, arrow tea.KeyMsg) tea.Cmd {
	_, cmd := s.Key(h, arrow)
	return cmd
}

func (s *PaletteSurface) View(surface.Host, string) string { return s.root.PaintPalette(&s.Palette) }

func (s *PaletteSurface) Footer() [][2]string { return PaletteHints() }

func PaletteHints() [][2]string {
	return [][2]string{{"↑↓", "move"}, {"↵", "run"}, {"esc", "close"}}
}

func (s *PaletteSurface) Owner() surface.Owner { return surface.Manager }

func (s *PaletteSurface) Dismissible() bool { return true }

func (s *PaletteSurface) Leave(surface.Host) {}

// PaletteWindowStart is the first match the card shows, so the cursor
// stays in view.
func PaletteWindowStart(cursor, total int) int {
	if total <= PaletteRows || cursor < PaletteRows/2 {
		return 0
	}
	return min(cursor-PaletteRows/2, total-PaletteRows)
}
