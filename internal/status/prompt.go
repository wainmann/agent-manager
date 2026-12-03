package status

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/cellbuf"
)

func HasTextBeforeCaret(engine *Engine, tool, row string, caretX int) bool {
	prefix, ok := engine.InputPrefix(tool, row)
	if !ok {
		return false
	}
	return textBetween(row, ansi.StringWidth(prefix), caretX)
}

// HasDraftBeforeCaret is HasTextBeforeCaret for a draft over the rows between the caret and the marker row.
func HasDraftBeforeCaret(engine *Engine, tool string, rows []string, caretX, caretY int) bool {
	row := rows[caretY]
	if _, ok := engine.InputPrefix(tool, row); ok {
		return HasTextBeforeCaret(engine, tool, row, caretX)
	}
	// cursor and command-code park the caret below everything they draw.
	if blankRows(rows[caretY:]) {
		return false
	}
	chrome := engine.tools[tool].chromeLine
	drafted := textBetween(row, 0, caretX)
	for y := caretY - 1; y >= 0; y-- {
		above := rows[y]
		if prefix, ok := engine.InputPrefix(tool, above); ok {
			return drafted || strings.TrimSpace(above[len(prefix):]) != ""
		}
		if strings.TrimSpace(above) == "" {
			continue
		}
		if engine.MatchesActivityCutoff(tool, above) || (chrome != nil && chrome.MatchString(strings.TrimRight(above, " \t"))) {
			return false
		}
		drafted = true
	}
	return false
}

// DraftOnComposerRow judges the composer's marker row under the caret by
// the hint the tool draws into its empty composer: any text on it that is
// not that hint is a draft, wherever the caret sits in it. judged is false
// where the rule cannot tell, for a tool with no composer_hint, a caret off
// a marker row, or a muted hint in a pane drawn with no pens at all, as
// under NO_COLOR. styled is the pane rows were stripped from.
func DraftOnComposerRow(engine *Engine, tool, styled string, rows []string, caretY int) (draft, judged bool) {
	tr, ok := engine.tools[tool]
	if !ok || tr.composerHint == "" {
		return false, false
	}
	row := rows[caretY]
	prefix, ok := engine.InputPrefix(tool, row)
	if !ok {
		return false, false
	}
	if tr.composerHint == HintMuted && !strings.Contains(styled, "\x1b[") {
		return false, false
	}
	start := ansi.StringWidth(prefix)
	text := strings.TrimSpace(textFrom(row, start))
	if text == "" {
		return false, true
	}
	switch tr.composerHint {
	case HintPlaceholder:
		return !tr.placeholder.MatchString(text), true
	case HintMuted:
		return drawnUnmuted(styled, start, caretY), true
	}
	return true, true
}

// The values composer_hint takes.
const (
	HintMuted       = "muted"
	HintPlaceholder = "placeholder"
	HintNone        = "none"
)

// textFrom is a row from a cell column on.
func textFrom(row string, column int) string {
	line := []rune(row)
	return string(line[RuneAtColumn(line, column):])
}

// drawnUnmuted reports a visible cell from column on, on row y of a styled
// pane, drawn in a pen other than a faint or a bright-black one.
func drawnUnmuted(styled string, column, y int) bool {
	// tmux writes a pen only where it changes, across rows too, so the
	// rows above the caret's are what set the pen its row starts in.
	lines := strings.Split(styled, "\n")[:y+1]
	width := 0
	for _, line := range lines {
		width = max(width, ansi.StringWidth(line))
	}
	screen := cellbuf.NewBuffer(width, len(lines))
	cellbuf.SetContent(screen, strings.Join(lines, "\n"))
	for x := column; x < width; x++ {
		cell := screen.Cell(x, y)
		// A wide rune's second cell carries no rune of its own.
		if cell.Rune == 0 || unicode.IsSpace(cell.Rune) {
			continue
		}
		if cell.Style.Attrs&cellbuf.FaintAttr == 0 && cell.Style.Fg != ansi.BrightBlack {
			return true
		}
	}
	return false
}

// DraftHead is what follows the prompt marker on the row a draft under the
// caret starts on, the nearest marker row at or above it, and whether that
// is the caret's own row.
func DraftHead(engine *Engine, tool string, rows []string, caretY int) (head string, underCaret bool) {
	for y := caretY; y >= 0; y-- {
		if prefix, ok := engine.InputPrefix(tool, rows[y]); ok {
			return strings.TrimSpace(rows[y][len(prefix):]), y == caretY
		}
	}
	return "", false
}

func blankRows(rows []string) bool {
	for _, row := range rows {
		if strings.TrimSpace(row) != "" {
			return false
		}
	}
	return true
}

func textBetween(row string, from, caretX int) bool {
	line := []rune(row)
	for cell := from; cell < caretX; {
		index := RuneAtColumn(line, cell)
		if index >= len(line) {
			return false
		}
		if !unicode.IsSpace(line[index]) {
			return true
		}
		cell += ansi.StringWidth(string(line[index]))
	}
	return false
}

func RuneAtColumn(line []rune, column int) int {
	cell := 0
	for i, r := range line {
		next := cell + ansi.StringWidth(string(r))
		if column < next {
			return i
		}
		cell = next
	}
	return len(line)
}

// PromptRules binds the engine's prompt rules to one tool.
type PromptRules struct {
	Engine *Engine
	Tool   string
}

func (r PromptRules) InputPrefix(row string) (string, bool) {
	return r.Engine.InputPrefix(r.Tool, row)
}

func (r PromptRules) TextBeforeCaret(row string, caretX int) bool {
	return HasTextBeforeCaret(r.Engine, r.Tool, row, caretX)
}

func (r PromptRules) ComposerIsEmpty(row string) bool {
	return r.Engine.ComposerIsEmpty(r.Tool, row)
}

func (r PromptRules) MatchesActivityCutoff(row string) bool {
	return r.Engine.MatchesActivityCutoff(r.Tool, row)
}

func (r PromptRules) ParksItsCaret() bool { return r.Engine.ParksItsCaret(r.Tool) }
