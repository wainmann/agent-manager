package ui

import (
	"strings"
	"testing"

	uidialogs "github.com/YoanWai/agent-manager/internal/ui/dialogs"
	uilaunch "github.com/YoanWai/agent-manager/internal/ui/spawn/launch"
	uisurface "github.com/YoanWai/agent-manager/internal/ui/surface"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// groupSurface is the open New Group card; a test that reads it without one
// open is wrong, so it panics rather than returning a half-built one.
func (m *Model) groupSurface() *uidialogs.GroupFormSurface {
	s, ok := surfaceOf[*uidialogs.GroupFormSurface](m)
	if !ok {
		panic("no group card is open")
	}
	return s
}

func (m *Model) groupFormOpen() bool {
	_, ok := surfaceOf[*uidialogs.GroupFormSurface](m)
	return ok
}

// pressGroupKey types into the card through Update, the way a terminal does.
func (m *Model) pressGroupKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) { return m.Update(msg) }

func (m *Model) submitGroupForm() (tea.Model, tea.Cmd) {
	return m.submitGroupFormWithReader(systemDirectoryPreflight{git: m.services.gitDrv})
}

// submitGroupFormWithReader presses the card's submit with a preflight the
// test controls, which Update cannot inject.
func (m *Model) submitGroupFormWithReader(reader directoryPreflight) (tea.Model, tea.Cmd) {
	s := m.groupSurface()
	key := s.Submit(s.ParentPath())
	if key.Action == uidialogs.GroupFormInvalid {
		m.reportErr(key.Err)
		return m, nil
	}
	return m, m.handleGroupFormSubmit(uidialogs.GroupFormSubmitMsg{Request: key.Request, Base: s.Base(), Remote: s.RemoteTarget()}, reader)
}

func (m *Model) viewGroupForm() string { return preparedView(m) }

func openGroupFormModel(t *testing.T) *Model {
	t.Helper()
	m := buildModel(t)
	m.layout.width, m.layout.height = 120, 34
	m.openGroupForm()
	return m
}

func TestGroupFormOpensFromTheNewGroupKey(t *testing.T) {
	t.Parallel()
	m := buildModel(t)
	m.layout.width, m.layout.height = 120, 34
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	if !m.groupFormOpen() {
		t.Fatalf("the new group key did not open the card, surfaces = %d", len(m.surfaces))
	}
	if !strings.Contains(preparedView(m), "New Group") {
		t.Fatal("the frame does not show the card")
	}
}

func TestGroupFormShowsItsDraftInANarrowCard(t *testing.T) {
	m := openGroupFormModel(t)
	m.groupSurface().SetDir("/src")
	for _, width := range []int{27, 24, 28} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 34})
		m.groupSurface().SetName("")
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("XYZ")})
		view := ansi.Strip(preparedView(m))
		for _, value := range []string{"name > XYZ", "path > /src", "parent root"} {
			if !strings.Contains(view, value) {
				t.Errorf("at %d columns, group form lost %q:\n%s", width, value, view)
			}
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 1, Height: 34})
	if view := ansi.Strip(preparedView(m)); !strings.Contains(view, "│") {
		t.Errorf("one-column group dialog is invisible: %q", view)
	}
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 34})
	if view := ansi.Strip(preparedView(m)); !strings.Contains(view, "> XYZ") {
		t.Errorf("resizing lost the draft: %q", view)
	}
}

func TestGroupFormEscClosesAndKeepsNothingBehind(t *testing.T) {
	t.Parallel()
	m := openGroupFormModel(t)
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.groupFormOpen() || len(m.surfaces) != 0 {
		t.Fatalf("esc left %d surfaces", len(m.surfaces))
	}
}

// The form holds a typed draft, so a stray click off the card keeps it.
func TestGroupFormKeepsItsDraftThroughAStrayClick(t *testing.T) {
	t.Parallel()
	m := openGroupFormModel(t)
	if m.top0().Dismissible() {
		t.Fatal("a form holding a draft says a stray click closes it")
	}
	m.groupSurface().SetName("draft")
	m = clickBackdrop(t, m)
	if !m.groupFormOpen() || m.groupSurface().Name() != "draft" {
		t.Fatal("a click off the card lost the draft")
	}
}

func (m *Model) top0() uisurface.Surface {
	s, _ := m.top()
	return s
}

// A completion for a form that has since closed is dropped, and one for a
// form reopened in its place carries another generation.
func TestGroupFormCompletionsAreFenced(t *testing.T) {
	t.Parallel()
	m := openGroupFormModel(t)
	stale := uilaunch.GroupRequest{Path: "x", Gen: m.groupSurface().Gen(), DraftName: "", DraftDir: m.groupSurface().Dir()}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.applyGroupEffect(stale, uilaunch.GroupResult{Path: "x"}, nil)
	if m.groupFormOpen() {
		t.Fatal("a completion opened or kept a popped form")
	}
	m.openGroupForm()
	m.applyGroupEffect(stale, uilaunch.GroupResult{Path: "x"}, nil)
	if !m.groupFormOpen() {
		t.Fatal("a stale completion closed the form that replaced it")
	}
}

func TestGroupFormBaseStepForAClosedFormIsDropped(t *testing.T) {
	t.Parallel()
	m := openGroupFormModel(t)
	gen := m.groupSurface().Gen()
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd := m.handleGroupBaseAsk(uidialogs.GroupBaseAskMsg{Gen: gen, Delta: 1}); cmd != nil {
		t.Fatal("a base step ran for a form that is gone")
	}
}

// applyBaseStep plays a base key's two hops: the ask the card sends the root,
// and the branch read the root answers it with.
func (m *Model) applyBaseStep(t *testing.T, step tea.Cmd) {
	t.Helper()
	read := m.stepCmd(t, step)
	if read == nil {
		return
	}
	m.applyTestMsg(t, read())
}
