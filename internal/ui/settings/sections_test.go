package settings

import (
	"slices"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/ui/presentation"
	"github.com/charmbracelet/x/ansi"
)

// Every row has one home: the six sections hold all of them, in this order.
func TestSectionsHoldEveryRowOnce(t *testing.T) {
	ctx, view := testContext(), viewContext()
	view.Envs = []Env{{Name: "work"}}
	s := openState(ctx)
	s.GlyphMode = presentation.GlyphModeNerd
	want := []struct {
		label  string
		fields []int
	}{
		{"Theme / appearance", []int{FieldTheme, FieldThemeAuto, FieldGlyphs, FieldAgentIcons, FieldBackground, FieldDensity, FieldSessionLayout, FieldHeader, FieldStats}},
		{"Review", []int{FieldLayout, FieldReviewScope}},
		{"Input", []int{FieldFocusKey, FieldArrowStep, FieldScrollStep, FieldMouse, FieldKeybindings}},
		{"Sessions", []int{FieldTool, FieldWorktree, FieldBaseFetch, FieldCoordination, FieldEditor, FieldCLIs, FieldPrompts, FieldEnvs}},
		{"Notifications", []int{FieldNotify, FieldNotifyFinish}},
		{"About / help", []int{FieldSetup, FieldDocs, FieldBugReport, FieldFeatureRequest, FieldUpdate, FieldCrashReports}},
	}
	frame := s.View(view)
	lines := strings.Split(ansi.Strip(frame.Body), "\n")
	if frame.Title != "⚙ Settings" || len(lines) != len(want) {
		t.Fatalf("Settings opens on %q with %d lines:\n%s", frame.Title, len(lines), frame.Body)
	}
	var seen []int
	for i, sec := range want {
		mark := "  "
		if i == 0 {
			mark = "❯ "
		}
		if lines[i] != mark+sec.label {
			t.Errorf("section line %d = %q, want %q", i, lines[i], mark+sec.label)
		}
		press(&s, ctx, "enter")
		if page := s.View(view); page.Title != "⚙ "+sec.label {
			t.Errorf("page title = %q, want %q", page.Title, "⚙ "+sec.label)
		}
		var fields []int
		for line := 0; ; line++ {
			field, ok := s.lines.At(line)
			if !ok {
				break
			}
			fields = append(fields, field)
		}
		if !slices.Equal(fields, sec.fields) {
			t.Errorf("%s paints %v, want %v", sec.label, fields, sec.fields)
		}
		seen = append(seen, fields...)
		press(&s, ctx, "esc", "down")
	}
	slices.Sort(seen)
	for field := range FieldCount {
		if field >= len(seen) || seen[field] != field {
			t.Fatalf("the sections hold %v, want every field from 0 to %d once", seen, FieldCount-1)
		}
	}
}

func TestSectionOpensAndEscGoesBackOneLevel(t *testing.T) {
	ctx := testContext()
	s := openState(ctx)
	if press(&s, ctx, "right", "l", "left", "h"); s.SectionOpen || s.Section != 0 || s.Dirty {
		t.Fatalf("←→ acted on the section list: section %d open %v", s.Section, s.SectionOpen)
	}
	if press(&s, ctx, "up"); s.Section != len(sections)-1 {
		t.Fatalf("up from the first section landed on %d", s.Section)
	}
	press(&s, ctx, "down", "down", "j", "k", "enter")
	if !s.SectionOpen || s.Section != 1 || s.Field != FieldLayout {
		t.Fatalf("enter on Review: section %d open %v field %d", s.Section, s.SectionOpen, s.Field)
	}
	if press(&s, ctx, "up"); s.Field != FieldReviewScope {
		t.Fatalf("up from the first row landed on %d, want the page's last row", s.Field)
	}
	if press(&s, ctx, "down"); s.Field != FieldLayout {
		t.Fatalf("down from the last row landed on %d, want the page's first row", s.Field)
	}
	split := s.LayoutSplit
	press(&s, ctx, "right")
	if result := press(&s, ctx, "esc"); result.Exit != Stay || s.SectionOpen || s.Section != 1 || !s.Dirty || s.LayoutSplit == split {
		t.Fatalf("esc on a page = %+v, section %d open %v dirty %v", result, s.Section, s.SectionOpen, s.Dirty)
	}
	if body := ansi.Strip(s.View(viewContext()).Body); !strings.Contains(body, "❯ Review") || strings.Contains(body, "review layout") {
		t.Fatalf("esc should show the list on the section just left:\n%s", body)
	}
	if result := press(&s, ctx, "esc"); result.Exit != Save {
		t.Fatalf("esc on the section list = %v, want Save", result.Exit)
	}
}

func TestEscFromASubPageReturnsToItsRow(t *testing.T) {
	ctx := testContext()
	for _, tc := range []struct {
		field int
		label string
		want  Result
	}{
		{FieldKeybindings, "Input", Result{SaveKeys: true}},
		{FieldCLIs, "Sessions", Result{SaveHidden: true}},
		{FieldPrompts, "Sessions", Result{}},
	} {
		s := openState(ctx)
		s.Show(tc.field)
		press(&s, ctx, "enter")
		if !s.KeyPicker && !s.CLIPicker && !s.Prompts.Open() {
			t.Fatalf("test setup: field %d opened no page", tc.field)
		}
		result := press(&s, ctx, "esc")
		if result.Exit != Stay || result.SaveKeys != tc.want.SaveKeys || result.SaveHidden != tc.want.SaveHidden {
			t.Errorf("esc from field %d's page = %+v", tc.field, result)
		}
		if title := s.View(viewContext()).Title; title != "⚙ "+tc.label || s.Field != tc.field {
			t.Errorf("esc from field %d's page shows %q on field %d, want %s", tc.field, title, s.Field, tc.label)
		}
	}
}

func TestClickAndWheelOnTheSectionList(t *testing.T) {
	ctx, view := testContext(), viewContext()
	s := openState(ctx)
	s.Wheel(1, ctx)
	if s.Wheel(1, ctx); s.Section != 2 || s.SectionOpen {
		t.Fatalf("two wheel notches moved to section %d, open %v", s.Section, s.SectionOpen)
	}
	if clickText(t, &s, ctx, view, "Notifications"); !s.SectionOpen || s.Field != FieldNotify {
		t.Fatalf("one click on a section should open it, open %v field %d", s.SectionOpen, s.Field)
	}
	if s.Wheel(1, ctx); s.Field != FieldNotifyFinish {
		t.Fatalf("the wheel on a page moved to %d", s.Field)
	}
}

// On a page esc only goes back, so no hint may pair it with saving.
func TestPageHintsSendEscBack(t *testing.T) {
	ctx, view := testContext(), viewContext()
	view.Envs = []Env{{Name: "work"}}
	s := openState(ctx)
	s.GlyphMode = presentation.GlyphModeNerd
	want := [][2]string{{"↑↓", "section"}, {"↵", "open"}, {"esc", "save and close"}}
	if hints := s.View(view).Hints; !slices.Equal(hints, want) {
		t.Fatalf("section list hints = %v, want %v", hints, want)
	}
	check := func(what string) {
		t.Helper()
		hints := s.View(view).Hints
		if !slices.Contains(hints, [2]string{"esc", "back"}) {
			t.Errorf("%s has no way back in %v", what, hints)
		}
		for _, hint := range hints {
			if strings.Contains(hint[0], "esc") && hint[1] == "save and close" {
				t.Errorf("%s says esc saves: %v", what, hints)
			}
		}
	}
	saves := map[int]bool{FieldEnvs: true, FieldUpdate: true, FieldEditor: true}
	for field := range FieldCount {
		s.Show(field)
		check(sections[s.Section].label)
		value := saves[field] || byField[field] != nil && field != FieldCLIs
		if got := slices.Contains(s.View(view).Hints, [2]string{"↵", "save and close"}); got != value {
			t.Errorf("field %d: ↵ save hint %v, want %v", field, got, value)
		}
	}
	s.Show(FieldUpdate)
	view.Latest = "v2.0.0"
	check("an update ready")
	view.Applying = true
	check("an update running")
	s.Show(FieldEditor)
	press(&s, ctx, "left")
	check("a custom editor")
}
