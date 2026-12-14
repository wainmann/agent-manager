package frame

import (
	"strings"

	"github.com/YoanWai/agent-manager/internal/ui/presentation"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	CardPaddingX = 3
	CardChromeX  = 2
	CardBodyRow  = 2

	cardMarginThreshold = 28
	cardMarginX         = 4
	minCardInnerWidth   = cardMarginThreshold - cardMarginX - CardChromeX - 2*CardPaddingX
)

type Fill func(s string, width int, bg string) string

func CardWidthFor(cols int) int {
	if cols < cardMarginThreshold {
		return cols
	}
	return min(64, cols-cardMarginX)
}

func cardPadding(width int) int {
	return min(CardPaddingX, max(0, (width-CardChromeX-minCardInnerWidth)/2))
}

func CardBodyColumn(width int) int { return 1 + cardPadding(width) }

func CardInnerWidth(width int) int { return max(0, width-CardChromeX-2*cardPadding(width)) }

// ChromeRows is the rows a card spends around its body: the title edge and
// the blank under it, the blank above the hint, the hint's rule and its
// hintRows rows, and the bottom edge; status adds the status block above the
// hint.
func ChromeRows(hintRows int, status bool) int {
	rows := 5 + hintRows
	if status {
		rows += 2
	}
	return rows
}

// Context is the terminal a card floats over. Status is the status line the
// frame would show if it had one.
type Context struct {
	Width  int
	Height int
	Status string
}

// Chrome is what painting a card needs from the live theme: its edge tone,
// the accent its title reads in, the block fill inside it, and the caps on
// its foot.
type Chrome struct {
	Border lipgloss.Style
	Title  lipgloss.Style
	Block  string
	Cap    Cap
	Mode   presentation.GlyphMode
}

// Box is a card's own lines, before the backdrop surrounds them, and the keys
// its foot paints, from the card's own first row and column.
func Box(ctx Context, chrome Chrome, width int, title, body string, hint [][2]string, fill Fill) ([]string, KeyHits) {
	width = min(width, ctx.Width)
	if width < 1 {
		return nil, nil
	}
	edge := chrome.Border.Render("│")
	if width == 1 {
		return []string{fill(edge, width, chrome.Block)}, nil
	}
	inner := CardInnerWidth(width)
	pad := strings.Repeat(" ", cardPadding(width))

	row := func(line string) string {
		return fill(edge+pad+presentation.PadRight(line, inner)+pad+edge, width, chrome.Block)
	}
	rule := func(left, right string) string {
		return fill(chrome.Border.Render(left+strings.Repeat("─", width-2)+right), width, chrome.Block)
	}

	lines := []string{titleRow(width, title, chrome, fill), row("")}
	if body != "" {
		for _, line := range strings.Split(body, "\n") {
			lines = append(lines, row(line))
		}
	}
	if ctx.Status != "" {
		lines = append(lines, row(""), row(ctx.Status))
	}
	if body != "" {
		lines = append(lines, row(""))
	}
	var hits KeyHits
	if len(hint) > 0 {
		lines = append(lines, rule("├", "┤"))
		foot := PaintInline(hint, inner, chrome.Cap)
		for _, hit := range foot.Hits {
			if hit.X0 < inner {
				hit.X1 = min(hit.X1, inner)
				hits = append(hits, hit)
			}
		}
		hits = hits.Moved(CardBodyColumn(width), len(lines))
		for _, line := range strings.Split(foot.Text, "\n") {
			lines = append(lines, row(line))
		}
	}
	g := presentation.ChromeFor(chrome.Mode)
	lines = append(lines, rule(g.BottomLeftGlyph, g.BottomRightGlyph))
	return lines, hits
}

// titleRow sets the title into the top edge, so the frame names the dialog
// instead of spending a content row on it.
func titleRow(width int, title string, chrome Chrome, fill Fill) string {
	g := presentation.ChromeFor(chrome.Mode)
	if width <= 6 {
		return fill(chrome.Border.Render(g.TopLeftGlyph+strings.Repeat("─", width-CardChromeX)+g.TopRightGlyph), width, chrome.Block)
	}
	label := " " + chrome.Title.Render(ansi.Truncate(title, width-6, "…")) + " "
	dashes := width - 4 - lipgloss.Width(label)
	head := chrome.Border.Render(g.TopLeftGlyph+"──") + label + chrome.Border.Render(strings.Repeat("─", dashes)+g.TopRightGlyph)
	return fill(head, width, chrome.Block)
}

// Placement is where the frame centers a box: its first row, and the columns
// it spans.
func Placement(ctx Context, box []string) (top, left, right int) {
	width := MaxLineWidth(box)
	height := max(ctx.Height, len(box))
	left = max((ctx.Width-width)/2, 0)
	top = max((height-len(box))/2, 0)
	return top, left, left + width
}

func MaxLineWidth(lines []string) int {
	width := 0
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			width = w
		}
	}
	return width
}
