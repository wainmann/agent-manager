package claude

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// blankedMarker is a row opening on one styled cell captured as a space,
// the shape a blinking marker's off frame takes under capture-pane -e.
var blankedMarker = regexp.MustCompile(`^((?:\x1b\[[0-9;:]*m)+) (\x1b\[39m )`)

// composerTop is the composer's top border over its input row.
var composerTop = regexp.MustCompile(`(?m)^─{4,}.*\n❯`)

// The bullet of a step still running blinks, and its off frame is a blank
// cell. screen writes the bullet back, so the step reads the same in both
// frames.
func screen(pane string) string {
	lines := strings.Split(pane, "\n")
	for i, line := range lines {
		lines[i] = blankedMarker.ReplaceAllString(line, "${1}⏺${2}")
	}
	return withoutBand(ansi.Strip(strings.Join(lines, "\n")))
}

// withoutBand blanks a plugin's band that opens on a message bullet, which
// would read as a message newer than the turn summary above it. The band sits
// over the one row Claude keeps free above the composer. Two blank rows or
// more part it from the transcript, whose messages are one blank row apart.
func withoutBand(pane string) string {
	borders := composerTop.FindAllStringIndex(pane, -1)
	if len(borders) == 0 {
		return pane
	}
	lines := strings.Split(pane, "\n")
	blank := func(i int) bool { return i >= 0 && strings.TrimSpace(lines[i]) == "" }

	end := strings.Count(pane[:borders[len(borders)-1][0]], "\n")
	if blank(end - 1) {
		end--
	}
	start := end
	for start > 0 && !blank(start-1) {
		start--
	}
	if !blank(start-1) || !blank(start-2) {
		return pane
	}
	for i := start; i < end; i++ {
		if strings.HasPrefix(lines[i], "● ") || strings.HasPrefix(lines[i], "⏺ ") {
			clear(lines[i:end])
			return strings.Join(lines, "\n")
		}
	}
	return pane
}
