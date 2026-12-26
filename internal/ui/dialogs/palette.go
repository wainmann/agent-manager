package dialogs

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// PaletteItem is one thing the command palette can do: open an agent, or
// run one of the manager's actions. Key is the shortcut that does the
// same, painted beside it so the palette teaches the keys as it is used.
type PaletteItem struct {
	ID     string // stable across opens, for the recent list
	Title  string
	Note   string // dim text after the title: the agent's group, say
	Key    string
	Status string // an agent's status, painted as its dot
}

// Palette is the command palette's state: the query, the items it was
// opened over and the ones the query keeps, best match first.
type Palette struct {
	Input   textinput.Model
	items   []PaletteItem
	recent  []string
	matches []PaletteItem
	cursor  int
}

// NewPalette opens the palette over items. recent are item IDs, the most
// recently run first; with no query they lead the list.
func NewPalette(items []PaletteItem, recent []string) Palette {
	in := newField("type a command or an agent", 200)
	in.Prompt = ""
	in.Focus()
	p := Palette{Input: in, items: items, recent: recent}
	p.filter()
	return p
}

func (p *Palette) Matches() []PaletteItem { return p.matches }

func (p *Palette) Cursor() int { return p.cursor }

// Selected is the item under the cursor.
func (p *Palette) Selected() (PaletteItem, bool) {
	if p.cursor < 0 || p.cursor >= len(p.matches) {
		return PaletteItem{}, false
	}
	return p.matches[p.cursor], true
}

// Step moves the cursor, wrapping at either end.
func (p *Palette) Step(delta int) {
	if n := len(p.matches); n > 0 {
		p.cursor = ((p.cursor+delta)%n + n) % n
	}
}

// Point puts the cursor on match i.
func (p *Palette) Point(i int) bool {
	if i < 0 || i >= len(p.matches) {
		return false
	}
	p.cursor = i
	return true
}

type PaletteAction uint8

const (
	PaletteNone PaletteAction = iota
	PaletteCancel
	PaletteRun
)

// Key reads one key: esc closes, enter runs the item under the cursor,
// the arrows (and ctrl+n/ctrl+p, ctrl+j/ctrl+k) move it, and everything
// else edits the query.
func (p *Palette) Key(msg tea.KeyMsg) (PaletteAction, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return PaletteCancel, nil
	case "enter":
		if _, ok := p.Selected(); ok {
			return PaletteRun, nil
		}
		return PaletteNone, nil
	case "up", "ctrl+p", "ctrl+k", "shift+tab":
		p.Step(-1)
		return PaletteNone, nil
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.Step(1)
		return PaletteNone, nil
	}
	before := p.Input.Value()
	var cmd tea.Cmd
	p.Input, cmd = p.Input.Update(msg)
	if p.Input.Value() != before {
		p.filter()
	}
	return PaletteNone, cmd
}

// filter keeps the items the query matches, best first. With no query the
// recent items lead and the rest keep the order they were given in.
func (p *Palette) filter() {
	p.cursor = 0
	query := strings.TrimSpace(p.Input.Value())
	if query == "" {
		rank := make(map[string]int, len(p.recent))
		for i, id := range p.recent {
			rank[id] = i + 1
		}
		p.matches = append(p.matches[:0], p.items...)
		sort.SliceStable(p.matches, func(i, j int) bool {
			ri, rj := rank[p.matches[i].ID], rank[p.matches[j].ID]
			if ri == 0 || rj == 0 {
				return ri != 0 && rj == 0
			}
			return ri < rj
		})
		return
	}
	type scored struct {
		item  PaletteItem
		score int
	}
	var kept []scored
	for _, item := range p.items {
		if score, ok := FuzzyScore(query, item.Title+" "+item.Note); ok {
			for i, id := range p.recent {
				if id == item.ID {
					score += 8 - min(i, 8)
				}
			}
			kept = append(kept, scored{item, score})
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].score > kept[j].score })
	p.matches = p.matches[:0]
	for _, s := range kept {
		p.matches = append(p.matches, s.item)
	}
}

// FuzzyScore matches query against text as a subsequence, case ignored, and
// scores the match: letters that start a word or follow the one before
// score more, so "nwa" finds "next waiting agent" ahead of a word that
// only holds those letters. Each word of the query matches on its own,
// in any order, so "rename alpha" and "alpha rename" find the same row.
func FuzzyScore(query, text string) (int, bool) {
	total := 0
	for _, word := range strings.Fields(query) {
		score, ok := fuzzyWord(strings.ToLower(word), text)
		if !ok {
			return 0, false
		}
		total += score
	}
	return total, true
}

func fuzzyWord(word, text string) (int, bool) {
	lowerText := strings.ToLower(text)
	if i := strings.Index(lowerText, word); i >= 0 {
		// A whole run beats any scattered match.
		score := 10 * utf8.RuneCountInString(word)
		if before, _ := utf8.DecodeLastRuneInString(lowerText[:i]); i == 0 || !isWordRune(before) {
			score += 15
		}
		return score, true
	}
	return initials([]rune(lowerText), []rune(word), 0)
}

// initials matches want against text from position from, each letter
// either right after the one before it or at the start of a word, so "nwa"
// finds "Next agent Waiting" and "nag" finds "NAGent" but "ren" does not
// find the r, e and n scattered through "kill every live session".
func initials(text, want []rune, from int) (int, bool) {
	if len(want) == 0 {
		return 0, true
	}
	best, found := 0, false
	for i := from; i < len(text); i++ {
		if text[i] != want[0] || i > 0 && isWordRune(text[i-1]) {
			continue
		}
		// The letters after a word start may run on inside the word.
		run := 1
		for run < len(want) && i+run < len(text) && text[i+run] == want[run] {
			run++
		}
		for take := run; take >= 1; take-- {
			if rest, ok := initials(text, want[take:], i+take); ok {
				best, found = max(best, 5*take+rest), true
			}
		}
	}
	return best, found
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
