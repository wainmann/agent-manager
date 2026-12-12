package frame

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func plainFill(s string, width int, _ string) string {
	if w := ansi.StringWidth(s); w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func testChrome() Chrome {
	return Chrome{Title: lipgloss.NewStyle()}
}

func TestCardWidthForKeepsRoomAtBothEdges(t *testing.T) {
	if got := CardWidthFor(120); got != 64 {
		t.Fatalf("wide terminal card width = %d, want 64", got)
	}
	if got := CardWidthFor(40); got != 36 {
		t.Fatalf("narrow terminal card width = %d, want 36", got)
	}
}

func TestCardInnerWidthDropsChromeAndPadding(t *testing.T) {
	if got := CardInnerWidth(64); got != 56 {
		t.Fatalf("inner width = %d, want 56", got)
	}
}

func TestChromeRowsCountsTheStatusBlock(t *testing.T) {
	if got := ChromeRows(1, false); got != 6 {
		t.Fatalf("chrome rows = %d, want 6", got)
	}
	if got := ChromeRows(2, true); got != 9 {
		t.Fatalf("chrome rows with a status = %d, want 9", got)
	}
}

func TestBoxFramesTheTitleAndHint(t *testing.T) {
	lines, hits := Box(Context{Width: 40, Height: 12}, testChrome(), 30, "rename", "line", [][2]string{{"↵", "save"}}, plainFill)
	if len(lines) < 6 {
		t.Fatalf("a card with a body and a hint took %d rows:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	plain := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(plain, "rename") || !strings.Contains(plain, "line") || !strings.Contains(plain, "↵ save") {
		t.Fatalf("card lost its title, body or hint:\n%s", plain)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %+v, want one for the hint's key", hits)
	}
	if hits[0].Y != len(lines)-2 {
		t.Fatalf("hint hit row = %d, want the last body row %d", hits[0].Y, len(lines)-2)
	}
}

func TestNarrowCardFitsTheTerminal(t *testing.T) {
	for _, test := range []struct {
		cols, width, padding int
	}{
		{cols: 20, width: 20, padding: 1},
		{cols: 27, width: 27, padding: 3},
		{cols: 28, width: 24, padding: 3},
	} {
		t.Run(strconv.Itoa(test.cols), func(t *testing.T) {
			title := strings.Repeat("界", 30)
			body := strings.Repeat("x", 64)
			hint := [][2]string{{"esc", strings.Repeat("x", 64)}}
			ctx := Context{Width: test.cols, Height: 12, Status: body}
			if got := CardWidthFor(test.cols); got != test.width {
				t.Fatalf("card width = %d, want %d", got, test.width)
			}
			if got := FlexCardWidth(test.cols, title, body, hint, ctx.Status, testCap()); got != test.width {
				t.Fatalf("flex card width = %d, want %d", got, test.width)
			}
			lines, hits := Box(ctx, testChrome(), test.width, title, body, hint, plainFill)
			for _, line := range lines {
				if got := ansi.StringWidth(line); got != test.width {
					t.Errorf("row width = %d, want %d: %q", got, test.width, line)
				}
			}
			pad := strings.Repeat(" ", test.padding)
			if row := lines[CardBodyRow]; !strings.HasPrefix(row, "│"+pad+"x") || !strings.HasSuffix(row, pad+"│") {
				t.Errorf("body row has wrong padding: %q", row)
			}
			if len(hits) != 1 || hits[0].X0 != 1+test.padding || hits[0].X1 != test.width-1-test.padding {
				t.Errorf("hint hits outside visible hint: %+v", hits)
			}
		})
	}

	lines, _ := Box(Context{Width: 27}, testChrome(), 64, "title", "body", nil, plainFill)
	if got := MaxLineWidth(lines); got != 27 {
		t.Errorf("explicit card width = %d, want 27", got)
	}
}

func TestPlacementCentersOnTheFrame(t *testing.T) {
	box := []string{"aaaa", "bbbb"}
	top, left, right := Placement(Context{Width: 20, Height: 10}, box)
	if top != 4 || left != 8 || right != 12 {
		t.Fatalf("placement = top %d, left %d, right %d, want 4, 8, 12", top, left, right)
	}
}

func TestBoxShowsAnEdgeInOneColumn(t *testing.T) {
	lines, hits := Box(Context{Width: 1}, testChrome(), 64, "dialog", "draft", [][2]string{{"esc", "cancel"}}, plainFill)
	if len(lines) != 1 || ansi.Strip(lines[0]) != "│" || len(hits) != 0 {
		t.Fatalf("one-column card = %q with hits %+v, want one visible cell and no hint targets", lines, hits)
	}
}
