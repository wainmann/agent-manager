package status

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// InputDraft is the text typed into the tool's composer: what follows the
// last activity_cutoff match on its own row. A placeholder the composer
// paints on the empty row is the tool's wording, not a draft, and a tool
// whose composer sits above its cutoff (opencode, pi) cannot be read this
// way; ok is false for all of those.
func (e *Engine) InputDraft(tool, pane string) (string, bool) {
	tr, ok := e.tools[tool]
	if !ok || tr.activityCutoff == nil {
		return "", false
	}
	// An input_prefix declares a composer drawn above the cutoff
	// (opencode's ┃ box over ╹), so the text after a cutoff match is the
	// composer's frame, never a draft.
	if tr.inputPrefix != nil {
		return "", false
	}
	locs := tr.activityCutoff.FindAllStringIndex(pane, -1)
	if len(locs) == 0 {
		return "", false
	}
	rest := pane[locs[len(locs)-1][1]:]
	if lineEnd := strings.IndexByte(rest, '\n'); lineEnd >= 0 {
		rest = rest[:lineEnd]
	}
	draft := strings.TrimSpace(rest)
	if draft == "" {
		return "", false
	}
	if tr.placeholder != nil && tr.placeholder.MatchString(draft) {
		return "", false
	}
	return draft, true
}

// matchesWorkingRule reports whether a line is one of the tool's working
// signals — a spinner row, an interrupt hint — which narrate the turn
// rather than say anything, so a caller quoting output steps over them.
func (tr toolRules) matchesWorkingRule(line string) bool {
	for _, r := range tr.rules {
		if r.state == Working && r.re.MatchString(line) {
			return true
		}
	}
	return false
}

// InputPrefix returns the prompt marker a tool draws at the start of its
// input line, when row is that line. A tool may declare its own marker with
// input_prefix, which replaces the reuse of activity_cutoff here; one
// written on purpose may be zero-width, since a markerless composer (pi's
// blank row) still needs to be recognisable. Without that override the
// check reuses activity_cutoff, matched against a single row and anchored
// at its start, so a marker quoted further along the row cannot pass. A
// zero-width fallback match is no marker: a degenerate cutoff like ^ would
// otherwise stamp every row as a prompt.
func (e *Engine) InputPrefix(tool, row string) (string, bool) {
	tr, ok := e.tools[tool]
	if !ok {
		return "", false
	}
	override := tr.inputPrefix != nil
	cut := tr.inputPrefix
	if cut == nil {
		cut = tr.activityCutoff
		if cut == nil {
			return "", false
		}
	}
	loc := cut.FindStringIndex(row)
	if loc == nil || loc[0] != 0 || (loc[1] == 0 && !override) {
		return "", false
	}
	return row[:loc[1]], true
}

// MatchesActivityCutoff reports whether a single row opens with the tool's
// activity cutoff, i.e. is one of the rows that bound its input box. The
// arrow-step head check skips such rows when reading context above the
// caret, so a composer bounded by a rule (pi) reads cleanly.
func (e *Engine) MatchesActivityCutoff(tool, row string) bool {
	tr, ok := e.tools[tool]
	if !ok {
		return false
	}
	return tr.inputRow(row)
}

// inputRow reports whether a row opens with the tool's activity cutoff. A
// zero-width match is no marker, the same way InputPrefix reads one: a
// degenerate cutoff like ^ would otherwise stamp every row as input.
// InputPrefix's zero-width escape hatch is for an explicitly declared
// prefix (pi's ^); a cutoff never earns it.
func (tr toolRules) inputRow(row string) bool {
	if tr.activityCutoff == nil {
		return false
	}
	loc := tr.activityCutoff.FindStringIndex(row)
	return loc != nil && loc[0] == 0 && loc[1] > 0
}

// ComposerIsEmpty reports whether this composer row holds nothing to edit,
// which is how an empty composer is told from a draft for tools whose
// terminal cursor never enters the composer. Empty is either the
// placeholder a tool paints on a pristine prompt or nothing after the
// marker at all: command-code paints its placeholder until the first prompt
// is typed and never again, so the bare marker a cleared composer leaves
// behind is just as empty. A draft merely containing or ending with the
// placeholder stays a draft. False for a tool that declares no placeholder,
// which keeps every other tool on the marker rules.
func (e *Engine) ComposerIsEmpty(tool, row string) bool {
	tr, ok := e.tools[tool]
	if !ok || tr.composerPlaceholder == "" {
		return false
	}
	prefix, ok := e.InputPrefix(tool, row)
	if !ok {
		return false
	}
	rest := strings.TrimSpace(row[len(prefix):])
	return rest == "" || rest == tr.composerPlaceholder
}

// ParksItsCaret reports whether the tool paints its own composer cursor
// and rests the terminal caret away from where typing lands, which is
// what declaring composer_placeholder means. The focus crop treats such a
// tool's caret on a blank bottom row as furniture rather than a typing
// point.
func (e *Engine) ParksItsCaret(tool string) bool {
	tr, ok := e.tools[tool]
	return ok && tr.composerPlaceholder != ""
}

// HasComposerFocus reports whether the caret sits on an InputPrefix row at or past the prefix width.
func (e *Engine) HasComposerFocus(tool string, rows []string, caretX, caretY int) bool {
	if caretY < 0 || caretY >= len(rows) {
		return false
	}
	prefix, ok := e.InputPrefix(tool, rows[caretY])
	return ok && caretX >= ansi.StringWidth(prefix)
}

// ComposerText returns non-placeholder text across the focused composer's
// contiguous InputPrefix rows, both above and below caretY.
func (e *Engine) ComposerText(tool string, rows []string, caretX, caretY int) (string, bool) {
	tr, ok := e.tools[tool]
	if !ok || !e.HasComposerFocus(tool, rows, caretX, caretY) {
		return "", false
	}
	caretPrefix, _ := e.InputPrefix(tool, rows[caretY])
	gutter := strings.HasSuffix(caretPrefix, "┃")
	scan := func(dir int) int {
		edge := caretY
		for y := caretY + dir; y >= 0 && y < len(rows); y += dir {
			row := rows[y]
			prefix, isInput := e.InputPrefix(tool, row)
			if !isInput || e.MatchesActivityCutoff(tool, row) || (gutter && prefix != caretPrefix) {
				break
			}
			// OpenCode's Command Menu popup uses a single-space indent after ┃; composer input uses two.
			if tr.rowComposerText(row, prefix, ansi.StringWidth(prefix)) != "" && gutter && !strings.HasPrefix(row[len(prefix):], "  ") {
				break
			}
			edge = y
		}
		return edge
	}
	startY, endY := scan(-1), scan(1)
	// OpenCode's ┃ gutter composer draws its agent/model footer on the last gutter row.
	if gutter && endY > caretY {
		endY--
	}
	lines := make([]string, 0, endY-startY+1)
	for y := startY; y <= endY; y++ {
		prefix, _ := e.InputPrefix(tool, rows[y])
		col := ansi.StringWidth(prefix)
		if y == caretY {
			col = caretX
		}
		lines = append(lines, tr.rowComposerText(rows[y], prefix, col))
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}

func (tr toolRules) rowComposerText(row, prefix string, caretX int) string {
	tail := row[len(prefix):]
	trimmedLeft := strings.TrimLeft(tail, " \t\u00a0")
	trimmed := strings.TrimSpace(trimmedLeft)
	if trimmed == "" {
		return ""
	}
	// Ignore wide-pane side-panel text far to the right of an empty composer row.
	leadingCols := ansi.StringWidth(tail) - ansi.StringWidth(trimmedLeft)
	if caretX < ansi.StringWidth(prefix)+leadingCols && leadingCols >= 16 {
		return ""
	}
	if (tr.placeholder != nil && tr.placeholder.MatchString(trimmed)) || (tr.composerPlaceholder != "" && trimmed == tr.composerPlaceholder) {
		return ""
	}
	return trimmed
}
