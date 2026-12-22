package status

import (
	"regexp"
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

// ComposerHoldsDraft reports whether the composer under the caret holds a
// draft, wherever the caret sits in it. Text on the composer's marker row
// is a draft unless it is the hint a tool draws into an empty composer:
// wording input_placeholder matches, or text in a faint, italic or
// bright-black pen, which no tool draws typed text in. A pane that shows
// no composer marker row at or above the caret holds no draft, even when
// the tool draws typed text there without its marker, so a message goes
// in. A caret below the captured rows, which a pane and a caret read in
// two calls allow, sits on rows the capture left blank. styled is the pane
// as captured, escapes included.
func ComposerHoldsDraft(engine *Engine, tool, styled string, caretY int) bool {
	line, _, _ := ComposerDraftLine(engine, tool, styled, caretY)
	return line != ""
}

// ComposerDraftLine returns one line of draft text and the marker that
// identifies the composer, with its row index. The marker can be empty or include
// a border. A wrapped draft can have other lines outside the capture.
func ComposerDraftLine(engine *Engine, tool, styled string, caretY int) (line, marker string, markerRow int) {
	tr, ok := engine.tools[tool]
	if !ok {
		return "", "", -1
	}
	pane := composerPane{engine: engine, tool: tool, styled: styled, rows: strings.Split(engine.Plain(tool, styled), "\n")}
	rows := pane.rows
	if caretY < 0 {
		return "", "", -1
	}
	for caretY >= len(rows) {
		rows = append(rows, "")
	}
	// cursor and command-code park the caret below their footer. A caret
	// on a blank row with nothing but blank rows up to a marker row is
	// under a line the tool took and has yet to answer.
	parked, footer := blankRows(rows[caretY:]), false
	var draft string
	for y := caretY; y >= 0; y-- {
		row := rows[y]
		prefix, ok := engine.InputPrefix(tool, row)
		// When a draft starts with a blank line, tmux can trim the
		// separator after the marker. Only restore it above actual text.
		if !ok && draft != "" && strings.TrimSpace(row) != "" {
			prefix, ok = engine.InputPrefix(tool, row+" ")
			ok = ok && prefix == row+" "
		}
		if ok {
			if parked && !footer {
				return "", "", -1
			}
			if draft == "" {
				draft = pane.draftLine(y)
			}
			if draft == "" && y == caretY {
				return pane.continuedDraft(y), prefix, y
			}
			return draft, prefix, y
		}
		if strings.TrimSpace(row) == "" {
			continue
		}
		if parked {
			footer = true
			continue
		}
		if engine.MatchesActivityCutoff(tool, row) || (tr.chromeLine != nil && tr.chromeLine.MatchString(strings.TrimRight(row, " \t"))) {
			return "", "", -1
		}
		if draft == "" {
			draft = pane.draftLine(y)
		}
	}
	return "", "", -1
}

// composerPane is one captured pane, read for its composer.
type composerPane struct {
	engine *Engine
	tool   string
	styled string
	rows   []string
	// pens is the styled pane as cells, drawn on the first row whose pens
	// have to be read.
	pens *cellbuf.Buffer
}

// draftLine returns text on row y, past its prompt marker when it has one,
// that is not the tool's hint.
func (p *composerPane) draftLine(y int) string {
	prefix, _ := p.engine.InputPrefix(p.tool, p.rows[y])
	start := ansi.StringWidth(prefix)
	row := strings.TrimRightFunc(p.rows[y], unicode.IsSpace)
	// grok closes its composer row with the side of the box around it.
	if boxed := strings.TrimSuffix(row, "│"); boxed != row && strings.TrimRightFunc(boxed, unicode.IsSpace) != boxed {
		row = boxed
	}
	line := []rune(row)
	text := strings.TrimSpace(string(line[RuneAtColumn(line, start):]))
	if text == "" {
		return ""
	}
	if placeholder := p.engine.tools[p.tool].placeholder; placeholder != nil && placeholder.MatchString(text) {
		return ""
	}
	if p.mutedBetween(y, start, ansi.StringWidth(row)) {
		return ""
	}
	return text
}

// continuedDraft returns a draft that runs onto marker row y from the row
// above, for a composer that draws its marker on every row: a blank last
// line of that draft reads as an empty composer on its own. The row that
// bounds the composer (pi's rule) is not draft text.
func (p *composerPane) continuedDraft(y int) string {
	if y == 0 {
		return ""
	}
	above := p.rows[y-1]
	if _, ok := p.engine.InputPrefix(p.tool, above); !ok || p.engine.MatchesActivityCutoff(p.tool, above) {
		return ""
	}
	return p.draftLine(y - 1)
}

// mutedBetween reports whether every visible cell of row y from column
// start up to end is drawn faint, italic or bright black. A reverse-video
// cell is the caret a tool paints itself, on the first cell of a hint as
// of a draft, so it tells nothing and the cells after it decide.
func (p *composerPane) mutedBetween(y, start, end int) bool {
	if p.pens == nil {
		// tmux writes a pen only where it changes, across rows too, so
		// the rows above are what set the pen this row starts in.
		lines := strings.Split(p.styled, "\n")
		width := 0
		for _, line := range lines {
			width = max(width, ansi.StringWidth(line))
		}
		p.pens = cellbuf.NewBuffer(width, len(lines))
		cellbuf.SetContent(p.pens, p.styled)
	}
	muted := false
	for x := start; x < end; x++ {
		cell := p.pens.Cell(x, y)
		// A wide rune's second cell carries no rune of its own.
		if cell.Rune == 0 || unicode.IsSpace(cell.Rune) || cell.Style.Attrs&cellbuf.ReverseAttr != 0 {
			continue
		}
		if cell.Style.Attrs&(cellbuf.FaintAttr|cellbuf.ItalicAttr) == 0 && cell.Style.Fg != ansi.BrightBlack && cell.Style.Fg != ansi.IndexedColor(8) {
			return false
		}
		muted = true
	}
	return muted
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

var shellPromptWithAttachedMarker = regexp.MustCompile(`^[a-zA-Z0-9_.-]+@[a-zA-Z0-9_.-]+:[^\s$#]*[$#]$`)

// EmptyShellPromptAtCaret recognizes a shell prompt whose marker touches
// the path. Captures can omit the separator and spaces typed after it,
// so the cursor must be exactly one cell past the marker.
func (r PromptRules) EmptyShellPromptAtCaret(row string, caretX int) bool {
	prompt := strings.TrimSuffix(row, " ")
	return r.Tool == "terminal" && shellPromptWithAttachedMarker.MatchString(prompt) &&
		caretX == ansi.StringWidth(prompt)+1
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
