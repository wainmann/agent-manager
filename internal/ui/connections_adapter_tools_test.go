package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/remote"
	uilink "github.com/YoanWai/agent-manager/internal/ui/connections/link"
	uiquick "github.com/YoanWai/agent-manager/internal/ui/quick"
	uirail "github.com/YoanWai/agent-manager/internal/ui/rail"
	uisettings "github.com/YoanWai/agent-manager/internal/ui/settings"
	"github.com/YoanWai/agent-manager/internal/ui/spawn"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestNewSessionFormUsesRemoteEnabledToolsAndDefault(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	// Hide hermes locally so only the remote host offers it.
	m.settings.Cache.ApplyValues([]uisettings.Value{
		{Key: uisettings.HiddenToolsSetting, Value: "hermes"},
		{Key: uisettings.DefaultToolSetting, Value: "claude"},
	})
	fake.snapshot.Tools = []string{"hermes", "codex"}
	fake.snapshot.DefaultTool = "codex"
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	m.rail.Focus(boxGroup)
	m.openForm()
	if !formOpen(m) {
		t.Fatalf("form did not open: %q", m.errBar.text)
	}
	if !slices.Equal(formTools(m), []string{"hermes", "codex"}) || m.form().Tool() != "codex" {
		t.Fatalf("form tools = %v tool = %q, want [hermes codex] / codex", formTools(m), m.form().Tool())
	}
	// Completing a local settings load must keep the remote host's tools.
	m.applyCachedFormDefaults()
	if !slices.Equal(formTools(m), []string{"hermes", "codex"}) || m.form().Tool() != "codex" {
		t.Fatalf("after local settings load, form tools = %v tool = %q", formTools(m), m.form().Tool())
	}

	// Cycle from codex to hermes and submit on the remote connection.
	m.form().SetTools(formTools(m), 0)
	m.form().SetName("job")
	_, cmd := m.submitForm()
	m.runRemoteCmd(t, cmd)
	calls := fake.taken()
	if len(calls) != 1 || !slices.Contains(calls[0], "--tool=hermes") || !slices.Contains(calls[0], "--group=web") {
		t.Fatalf("calls = %q, want remote spawn with --tool=hermes", calls)
	}
}

func TestQuickBarUsesRemoteEnabledToolsAndSwitchesAcrossHosts(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	if err := m.services.store.CreateGroup("local", ""); err != nil {
		t.Fatal(err)
	}
	m.workspace.groups = append(m.workspace.groups, "local")
	m.rebuildRows()

	// Hide hermes locally; expose hermes + gemini on the remote connection.
	m.settings.Cache.ApplyValues([]uisettings.Value{
		{Key: uisettings.HiddenToolsSetting, Value: "hermes"},
		{Key: uisettings.DefaultToolSetting, Value: "claude"},
	})
	fake.snapshot.Tools = []string{"hermes", "gemini"}
	fake.snapshot.DefaultTool = "hermes"
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	// Open quick prompt on the local group first: local tools exclude hermes.
	localGroup := uirail.Selection{Kind: uirail.GroupRow, Group: "local"}
	m.rail.Focus(localGroup)
	m.openQuickMode()
	if m.quick() == nil {
		t.Fatalf("quick bar did not open: %q", m.errBar.text)
	}
	if slices.Contains(quickTools(m), "hermes") {
		t.Fatalf("local quick bar offered hidden hermes: %v", quickTools(m))
	}

	// Move cursor onto the remote group via applyRailDecision: switches to box's tools.
	moveTo := func(target uirail.Selection) {
		m.rail.Focus(target)
		m.applyRailDecision(uirail.Decision{SelectionEffect: uirail.SelectionEffectPreview})
	}
	moveTo(boxGroup)
	if !slices.Equal(quickTools(m), []string{"hermes", "gemini"}) || m.quick().Tool() != "hermes" {
		t.Fatalf("on remote group, quick tools = %v tool = %q, want [hermes gemini] / hermes", quickTools(m), m.quick().Tool())
	}

	// Tab cycles through the remote host's enabled tools only.
	m.handleQuickKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.quick().Tool() != "gemini" {
		t.Fatalf("after tab, tool = %q, want gemini", m.quick().Tool())
	}
	m.handleQuickKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.quick().Tool() != "hermes" {
		t.Fatalf("after second tab, tool = %q, want hermes", m.quick().Tool())
	}

	// Local settings refresh completing while aimed at box keeps box's tools.
	m.applyCachedQuickDefaults()
	if !slices.Equal(quickTools(m), []string{"hermes", "gemini"}) {
		t.Fatalf("after local settings load, quick tools = %v", quickTools(m))
	}

	m.quick().Input.SetValue("run on remote")
	_, cmd := m.handleQuickKey(tea.KeyMsg{Type: tea.KeyEnter})
	m.runRemoteCmd(t, cmd)
	calls := fake.taken()
	if len(calls) != 1 || !slices.Contains(calls[0], "--tool=hermes") || !slices.Contains(calls[0], "--group=web") {
		t.Fatalf("calls = %q, want remote spawn with --tool=hermes", calls)
	}

	// Moving back to the local group restores this machine's enabled tools.
	moveTo(localGroup)
	if slices.Contains(quickTools(m), "hermes") || m.quick().Tool() != "claude" {
		t.Fatalf("back on local group, quick tools = %v tool = %q, want local without hermes / claude", quickTools(m), m.quick().Tool())
	}
}

func TestRemoteToolsFallbackForOlderHostAndRefreshWhileOpen(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	m.settings.Cache.ApplyValues([]uisettings.Value{
		{Key: uisettings.HiddenToolsSetting, Value: "hermes"},
		{Key: uisettings.DefaultToolSetting, Value: "claude"},
	})
	// Legacy host snapshot with Tools == nil falls back to local enabled CLIs.
	fake.snapshot.Tools = nil
	fake.snapshot.DefaultTool = ""
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	m.rail.Focus(boxGroup)
	m.openForm()
	if !formOpen(m) || m.form().Tool() != "claude" || slices.Contains(formTools(m), "hermes") {
		t.Fatalf("legacy fallback form tools = %v tool = %q", formTools(m), m.form().Tool())
	}

	// Once a refresh arrives with remote tools, an untouched form adopts them.
	next := fake.snapshot
	next.Tools = []string{"hermes", "codex"}
	next.DefaultTool = "hermes"
	m.routeConnectionMsg(uilink.RefreshMsg{Host: "box", Gen: m.ssh.Gen(), State: uilink.Facts(remote.HostState{OK: true, Snapshot: next})})
	if !slices.Equal(formTools(m), []string{"hermes", "codex"}) || m.form().Tool() != "hermes" {
		t.Fatalf("after refresh, form tools = %v tool = %q, want [hermes codex] / hermes", formTools(m), m.form().Tool())
	}

	// After the user picks a tool, a later refresh must not overwrite it.
	m.runFormRequest(spawn.FormRequest{}, nil)
	m.form().SetWorktree(true) // marks DefaultsTouched
	m.form().SetTools(formTools(m), 1)
	next.Tools = []string{"gemini"}
	next.DefaultTool = "gemini"
	m.routeConnectionMsg(uilink.RefreshMsg{Host: "box", Gen: m.ssh.Gen(), State: uilink.Facts(remote.HostState{OK: true, Snapshot: next})})
	if m.form().Tool() != "codex" {
		t.Fatalf("refresh clobbered user-touched form tool: got %q, want codex", m.form().Tool())
	}
}

func TestRemoteToolsAllowSpawnWhenLocalAllHiddenAndRefuseWhenRemoteAllHidden(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	if err := m.services.store.CreateGroup("local", ""); err != nil {
		t.Fatal(err)
	}
	m.workspace.groups = append(m.workspace.groups, "local")
	m.rebuildRows()

	// Disable every CLI locally, but keep hermes enabled on box.
	allLocal := strings.Join(m.services.cfg.AgentToolNames(), ",")
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: uisettings.HiddenToolsSetting, Value: allLocal}})
	fake.snapshot.Tools = []string{"hermes"}
	fake.snapshot.DefaultTool = "hermes"
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	m.rail.Focus(boxGroup)
	m.openForm()
	if !formOpen(m) || m.form().Tool() != "hermes" {
		t.Fatalf("remote form should open even when all local CLIs are hidden: open=%t tool=%q err=%q", formOpen(m), m.form().Tool(), m.errBar.text)
	}
	m.closeForm()

	m.openQuickMode()
	if m.quick() == nil || m.quick().Tool() != "hermes" {
		t.Fatalf("remote quick bar should open even when all local CLIs are hidden: open=%t err=%q", m.quick() != nil, m.errBar.text)
	}
	m.closeQuick()

	// Flip it: enable local CLIs, disable every CLI on box.
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: uisettings.HiddenToolsSetting, Value: ""}})
	fake.snapshot.Tools = []string{}
	fake.snapshot.DefaultTool = ""
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	m.openForm()
	if formOpen(m) || !strings.Contains(m.errBar.text, "no CLIs enabled on box") {
		t.Fatalf("form on empty-tools remote: open=%t err=%q", formOpen(m), m.errBar.text)
	}
	m.openQuickMode()
	if m.quick() != nil || !strings.Contains(m.errBar.text, "no CLIs enabled on box") {
		t.Fatalf("quick bar on empty-tools remote: open=%t err=%q", m.quick() != nil, m.errBar.text)
	}

	// Opening quick bar on local then moving onto empty-tools remote shows "no CLIs" and refuses spawn.
	m.rail.Focus(uirail.Selection{Kind: uirail.GroupRow, Group: "local"})
	m.openQuickMode()
	m.rail.Focus(boxGroup)
	m.applyRailDecision(uirail.Decision{SelectionEffect: uirail.SelectionEffectPreview})
	if view := ansi.Strip(m.viewQuickBar(120, uiquick.BarMaxRows)); !strings.Contains(view, "no CLIs") {
		t.Fatalf("quick bar view on empty-tools remote:\n%s", view)
	}
	m.quick().Input.SetValue("hello")
	if _, cmd := m.handleQuickKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || !strings.Contains(m.errBar.text, "no CLIs enabled on box") {
		t.Fatalf("submit on empty-tools remote: cmd=%v err=%q", cmd, m.errBar.text)
	}
}

func TestRemoteCatalogDoesNotOpenLocalOutdatedHint(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	fake.snapshot.Tools = []string{"hermes"}
	fake.snapshot.DefaultTool = "hermes"
	setHost(m, "box", uilink.Facts(remote.HostState{OK: true, Snapshot: fake.snapshot}))

	m.rail.Focus(boxGroup)
	m.openForm()
	if m.catalogToolActive("hermes") {
		t.Fatal("remote form should not mark local catalog active for outdated CLI hints")
	}
	m.closeForm()

	m.openQuickMode()
	if m.catalogToolActive("hermes") {
		t.Fatal("remote quick bar should not mark local catalog active for outdated CLI hints")
	}
}
