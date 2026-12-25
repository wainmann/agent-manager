package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/catalog"
	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
	uiquick "github.com/YoanWai/agent-manager/internal/ui/quick"
	uisettings "github.com/YoanWai/agent-manager/internal/ui/settings"
	"github.com/YoanWai/agent-manager/internal/ui/spawn"
	uilaunch "github.com/YoanWai/agent-manager/internal/ui/spawn/launch"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var (
	plainAnswer = catalog.Catalog{
		Models: []catalog.Model{{ID: "alpha", Default: true}, {ID: "shared", Efforts: []string{"low", "high"}}},
		Profiles: []catalog.Profile{{Name: "one", Models: []catalog.Model{
			{ID: "alpha", Default: true}, {ID: "shared", Efforts: []string{"low", "high"}},
		}}},
	}
	workAnswer = catalog.Catalog{
		Models:   []catalog.Model{{ID: "beta", Default: true}, {ID: "shared", Efforts: []string{"max", "low"}}},
		Profiles: []catalog.Profile{{Name: "solo", Models: []catalog.Model{{ID: "beta"}}}},
	}
)

// environments gives m a claude with an answer kept for no environment and
// one for work, and a group that launches under each.
func environments(t *testing.T, m *Model) *Model {
	t.Helper()
	m.layout.width, m.layout.height = 160, 50
	m.services.configDir = t.TempDir()
	tool := m.services.cfg.CLIs["claude"]
	tool.Models, tool.CatalogCommand = shippedCLI(t, "opencode").Models, "sh"
	tool.ModelArgs, tool.EffortArgs, tool.ProfileArgs = "--model {model}", "--effort {effort}", "--profile {profile}"
	m.services.cfg.CLIs["claude"] = tool
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: uisettings.DefaultToolSetting, Value: "claude"}})
	defineEnvs(t, m, "work")
	testenv.Must(t, catalog.Keep(m.services.configDir, "claude", tool, store.EnvProfile{}, plainAnswer))
	testenv.Must(t, catalog.Keep(m.services.configDir, "claude", tool, workProfile(t, m), workAnswer))
	for _, group := range []string{"home", "office"} {
		testenv.Must(t, m.services.store.CreateGroup(group, t.TempDir()))
	}
	testenv.Must(t, m.services.store.SetGroupEnvironment("office", "work"))
	m.applyCmd(t, m.refreshCmd())
	return m
}

func workProfile(t *testing.T, m *Model) store.EnvProfile {
	t.Helper()
	vars, err := m.services.store.LaunchEnv("work")
	testenv.Must(t, err)
	return store.EnvProfile{Name: "work", Vars: vars}
}

// settle runs cmd and what follows from it as far as a catalog is read.
func settle(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, next := range msg {
			settle(t, m, next)
		}
	case uilaunch.ProfileMsg, uilaunch.CatalogMsg:
		_, next := m.Update(msg)
		settle(t, m, next)
	}
}

func press(t *testing.T, m *Model, msg tea.Msg) {
	t.Helper()
	_, cmd := m.Update(msg)
	settle(t, m, cmd)
}

func wantFormModels(t *testing.T, m *Model, when string, want ...string) {
	t.Helper()
	if got := m.form().Choice().Suggestions(m.spawnHost(), "claude"); !slices.Equal(got, want) {
		t.Fatalf("%s the form lists %q, want %q", when, got, want)
	}
}

func wantQuickModels(t *testing.T, m *Model, when string, want ...string) {
	t.Helper()
	if got := m.quick().Choice().Suggestions(m.quickBarHost(), "claude"); !slices.Equal(got, want) {
		t.Fatalf("%s the bar lists %q, want %q", when, got, want)
	}
}

func formLaunch(t *testing.T, m *Model) spawn.Pick {
	t.Helper()
	choice := m.form().Choice()
	picked, err := choice.Launch(m.spawnHost(), "claude", choice.FilterValue())
	testenv.Must(t, err)
	return picked
}

func TestFormListsTheModelsOfItsEnvironment(t *testing.T) {
	m := environments(t, buildModel(t))
	remembered := spawn.Pick{Model: "alpha"}
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: "choice.claude", Value: `{"Model":"alpha"}`}})
	m.selectGroupRow(t, "office")
	press(t, m, key("n"))
	wantFormModels(t, m, "opened on office,", "", "beta", "shared")
	if picked := formLaunch(t, m); picked != (spawn.Pick{}) {
		t.Fatalf("a model work does not list launches as %+v", picked)
	}
	m.form().FocusField(m.spawnHost(), spawn.FieldEnv)
	press(t, m, key("right"))
	wantFormModels(t, m, "stepped to none,", "", "alpha", "shared")
	if picked := formLaunch(t, m); picked != remembered {
		t.Fatalf("back on none the pick is %+v, want %+v", picked, remembered)
	}
	x, y := bodyCell(t, m, "none ▸")
	_, cmd := leftClickCmd(m, x, y)
	settle(t, m, cmd)
	wantFormModels(t, m, "clicked to work,", "", "beta", "shared")

	m.form().FocusField(m.spawnHost(), spawn.FieldName)
	press(t, m, key("esc"))
	press(t, m, key("n"))
	m.form().FocusField(m.spawnHost(), spawn.FieldGroup)
	for m.form().GroupPath() != "home" {
		press(t, m, key("right"))
	}
	wantFormModels(t, m, "moved to home,", "", "alpha", "shared")
}

func TestAChoiceIsPlacedByNameUnderAnotherEnvironment(t *testing.T) {
	m := environments(t, buildModel(t))
	m.selectGroupRow(t, "home")
	press(t, m, key("n"))
	host := m.spawnHost()
	m.form().Choice().CycleProfile(host, "claude", 1)
	m.form().Choice().PickEntry(host, "claude", 2)
	m.form().Choice().CycleEffort(host, "claude", 1)
	picked := spawn.Pick{Model: "shared", Effort: "low", Profile: "one"}
	if got := formLaunch(t, m); got != picked {
		t.Fatalf("picked %+v, want %+v", got, picked)
	}
	m.form().FocusField(host, spawn.FieldEnv)
	press(t, m, key("right"))
	if got, want := formLaunch(t, m), (spawn.Pick{Model: "shared", Effort: "low"}); got != want {
		t.Fatalf("under work the pick is %+v, want %+v", got, want)
	}
	press(t, m, key("right"))
	if got := formLaunch(t, m); got != picked {
		t.Fatalf("back under none the pick is %+v, want %+v", got, picked)
	}
}

func TestALateAnswerStaysWithItsEnvironment(t *testing.T) {
	m := environments(t, buildModel(t))
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: "choice.claude", Value: `{"Model":"alpha"}`}})
	m.selectGroupRow(t, "home")
	press(t, m, key("n"))
	m.form().FocusField(m.spawnHost(), spawn.FieldEnv)
	m.Update(key("right"))
	wantFormModels(t, m, "waiting for work,")
	if body := formBody(m); !strings.Contains(body, "reading models from claude") {
		t.Fatalf("form waiting for work:\n%s", body)
	}
	look := uilaunch.CatalogKey{Tool: "claude", Env: "work"}
	read := m.ledger.spawner.EnsureCatalog(m.services.cfg, m.services.configDir, m.services.store, look, m.services.now())
	_, ask := m.Update(read())
	press(t, m, key("right"))
	late := config.OutdatedToolError{Binary: "claude", Installed: "1", Minimum: "2"}
	m.Update(uilaunch.CatalogMsg{Tool: "claude", Env: workProfile(t, m), Err: late})
	if hintOpen(m) {
		t.Fatal("an answer for another environment opened the update dialog")
	}
	settle(t, m, ask)
	wantFormModels(t, m, "after work answered,", "", "alpha", "shared")
	if got := formLaunch(t, m); got.Model != "alpha" {
		t.Fatalf("the late answer moved the pick to %+v", got)
	}
	press(t, m, key("right"))
	wantFormModels(t, m, "back on work,", "", "beta", "shared")
}

func TestQuickBarListsTheModelsOfItsEnvironment(t *testing.T) {
	m := environments(t, buildModel(t))
	m.selectGroupRow(t, "home")
	settle(t, m, m.openQuickMode())
	wantQuickModels(t, m, "on home", "", "alpha", "shared")
	press(t, m, key("down"))
	if group := m.quickTargetGroup(); group != "office" {
		t.Fatalf("down moved the target to %q", group)
	}
	wantQuickModels(t, m, "on office", "", "beta", "shared")

	press(t, m, tea.KeyMsg{Type: tea.KeyCtrlL})
	if m.quick().Picking() != uiquick.PickModel {
		t.Fatalf("ctrl+l opened no list: %q", m.errBar.text)
	}
	press(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	press(t, m, key("x"))
	if m.quick().Picking() != uiquick.PickNone || m.quick().Input.Value() != "x" {
		t.Fatalf("after ctrl+g the list is %d and the prompt %q", m.quick().Picking(), m.quick().Input.Value())
	}
	wantQuickModels(t, m, "after ctrl+g", "", "alpha", "shared")
	at := slices.IndexFunc(m.quick().Hits(), func(hit uiquick.Hit) bool { return hit.Action == uiquick.ClickEnv })
	hit := m.quick().Hits()[at]
	_, cmd := leftClickCmd(m, hit.X0+m.quick().OriginX, hit.Line+m.quick().OriginY)
	settle(t, m, cmd)
	wantQuickModels(t, m, "after a click on env", "", "beta", "shared")
}

// The group's default can change in another manager while the bar is open.
func TestQuickBarFollowsAGroupDefaultChangedElsewhere(t *testing.T) {
	m := environments(t, buildModel(t))
	m.selectGroupRow(t, "home")
	settle(t, m, m.openQuickMode())
	testenv.Must(t, m.services.store.SetGroupEnvironment("home", "work"))
	listing := m.refreshCmd()().(refreshMsg)
	listing.listedAt = m.freshListingAt()
	press(t, m, listing)
	wantQuickModels(t, m, "after the default changed", "", "beta", "shared")
}

func TestAnOpenFormNoticesItsProfileWasEditedOrRemoved(t *testing.T) {
	m := environments(t, buildModel(t))
	refresh := func() {
		listing := m.refreshCmd()().(refreshMsg)
		listing.listedAt = m.freshListingAt()
		press(t, m, listing)
		if m.followChoiceEnv() != nil {
			t.Fatal("the profile is looked up again on every message")
		}
	}
	m.selectGroupRow(t, "office")
	press(t, m, key("n"))
	wantFormModels(t, m, "before the edit,", "", "beta", "shared")

	_, err := m.services.store.SetEnvVars("work", map[string]string{"AM_TEST_ENV": "edited"})
	testenv.Must(t, err)
	testenv.Must(t, catalog.Keep(m.services.configDir, "claude", m.services.cfg.CLIs["claude"], workProfile(t, m), plainAnswer))
	refresh()
	wantFormModels(t, m, "after the edit,", "", "alpha", "shared")

	_, err = m.services.store.DeleteEnvProfile("work")
	testenv.Must(t, err)
	refresh()
	wantFormModels(t, m, "after the removal,")
}

func TestABarOnAConnectionReadsNoEnvironment(t *testing.T) {
	m := environments(t, connectedModel(t, &fakeSSH{}))
	m.selectGroupRow(t, "home")
	settle(t, m, m.openQuickMode())
	press(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	wantQuickModels(t, m, "stepped to work", "", "beta", "shared")
	m.rail.Focus(boxGroup)
	press(t, m, nil)
	wantQuickModels(t, m, "on the connection", "", "alpha", "shared")
}

func TestABarBackFromAConnectionHasItsRememberedPick(t *testing.T) {
	m := environments(t, connectedModel(t, &fakeSSH{}))
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: "choice.claude", Value: `{"Model":"alpha"}`}})
	m.selectGroupRow(t, "office")
	settle(t, m, m.openQuickMode())
	m.rail.Focus(boxGroup)
	press(t, m, nil)
	quickPick := func() spawn.Pick {
		picked, err := m.quick().Choice().Launch(m.quickBarHost(), "claude", "")
		testenv.Must(t, err)
		return picked
	}
	if picked := quickPick(); picked != (spawn.Pick{}) {
		t.Fatalf("this machine's pick reached the connection as %+v", picked)
	}
	m.selectGroupRow(t, "home")
	press(t, m, nil)
	if picked, want := quickPick(), (spawn.Pick{Model: "alpha"}); picked != want {
		t.Fatalf("back on home the pick is %+v, want %+v", picked, want)
	}
}

func TestAnEditedOrRemovedProfileIsNotOfferedItsOldModels(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	m := environments(t, buildModel(t))
	dir := t.TempDir()
	asked := filepath.Join(dir, "asked")
	script := filepath.Join(dir, "cli")
	testenv.Must(t, os.WriteFile(script, []byte("#!/bin/sh\necho x >> "+asked+"\n[ \"$AM_TEST_ENV\" = broken ] && exit 1\necho p/$AM_TEST_ENV\n"), 0o755))
	tool := m.services.cfg.CLIs["claude"]
	tool.CatalogCommand = script
	m.services.cfg.CLIs["claude"] = tool
	asks := func() int {
		raw, _ := os.ReadFile(asked)
		return strings.Count(string(raw), "x")
	}
	edit := func(value string) {
		_, err := m.services.store.SetEnvVars("work", map[string]string{"AM_TEST_ENV": value})
		testenv.Must(t, err)
	}
	// reopen returns before the profile is read, with what is still to run.
	reopen := func() tea.Cmd {
		if m.form() != nil {
			press(t, m, key("esc"))
		}
		_, cmd := m.Update(key("n"))
		return cmd
	}
	m.selectGroupRow(t, "office")
	edit("first")
	settle(t, m, reopen())
	wantFormModels(t, m, "asked under the first value,", "", "p/first")
	settle(t, m, reopen())
	wantFormModels(t, m, "reopened,", "", "p/first")
	if asks() != 1 {
		t.Fatalf("an unedited profile was asked %d times", asks())
	}

	edit("second")
	pending := reopen()
	wantFormModels(t, m, "before the edited profile is read,")
	settle(t, m, pending)
	wantFormModels(t, m, "after an edit,", "", "p/second")

	edit("broken")
	settle(t, m, reopen())
	wantFormModels(t, m, "after a failure,")
	edit("mended")
	settle(t, m, reopen())
	wantFormModels(t, m, "after the failed profile was edited,", "", "p/mended")

	_, err := m.services.store.DeleteEnvProfile("work")
	testenv.Must(t, err)
	settle(t, m, reopen())
	wantFormModels(t, m, "under a removed profile,")
	if note, listed := spawn.ModelNote(m.spawnHost(), "claude", spawn.Styles{}); listed || !strings.Contains(ansi.Strip(note), "no longer exists") {
		t.Fatalf("model row under a removed profile: %q", note)
	}
}

// The answer to a question asked before an edit is not the edited profile's.
func TestAnAnswerFromBeforeAnEditIsDropped(t *testing.T) {
	m := environments(t, buildModel(t))
	m.selectGroupRow(t, "office")
	press(t, m, key("n"))
	before := workProfile(t, m)
	_, err := m.services.store.SetEnvVars("work", map[string]string{"AM_TEST_ENV": "edited"})
	testenv.Must(t, err)
	testenv.Must(t, catalog.Keep(m.services.configDir, "claude", m.services.cfg.CLIs["claude"], workProfile(t, m), plainAnswer))
	press(t, m, key("esc"))
	press(t, m, key("n"))
	press(t, m, uilaunch.CatalogMsg{Tool: "claude", Env: before, Cat: workAnswer})
	wantFormModels(t, m, "after the older answer landed,", "", "alpha", "shared")
}
