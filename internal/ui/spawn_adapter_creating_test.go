package ui

import (
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/catalog"
	"github.com/YoanWai/agent-manager/internal/sessioncmd"
	"github.com/YoanWai/agent-manager/internal/testenv"
	uilink "github.com/YoanWai/agent-manager/internal/ui/connections/link"
	uirail "github.com/YoanWai/agent-manager/internal/ui/rail"
	uisettings "github.com/YoanWai/agent-manager/internal/ui/settings"
	"github.com/YoanWai/agent-manager/internal/ui/spawn"
	uilaunch "github.com/YoanWai/agent-manager/internal/ui/spawn/launch"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func pressKey(m *Model, key tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: key})
	return cmd
}

func queuedSpawns(m *Model) int { return len(m.creatingSessions()) }

func TestEnterClosesTheFormAndSelectsACreatingRow(t *testing.T) {
	for _, host := range []string{"", "box"} {
		t.Run("host "+host, func(t *testing.T) {
			m := buildModel(t)
			if host != "" {
				m = connectedModel(t, &fakeSSH{})
				m.rail.Focus(boxGroup)
			}
			m.layout.width, m.layout.height = 120, 40
			m.openForm()
			m.form().SetName("job")
			pressKey(m, tea.KeyEnter)
			if formOpen(m) {
				t.Fatal("the form stayed open while its session is created")
			}
			creating, ok := m.selectedCreating()
			if !ok || creating.host != host || creating.row.DisplayName != "job" {
				t.Fatalf("selected %+v (creating %v), want the job row", m.railSelection(), ok)
			}
			if !m.needsLoaderTick() {
				t.Fatal("the creating row does not keep its spinner ticking")
			}
			if frame := ansi.Strip(m.View()); !strings.Contains(frame, "creating…") {
				t.Fatalf("frame shows no creating row:\n%s", frame)
			}
			pressKey(m, tea.KeyEnter)
			if m.errBar.text != "" || queuedSpawns(m) != 1 || m.focused() || formOpen(m) {
				t.Fatalf("second enter: status %q, spawns %d", m.errBar.text, queuedSpawns(m))
			}
		})
	}
}

func TestACreatingRowIgnoresActionsThatNeedItsSession(t *testing.T) {
	m := buildModel(t)
	createSession(t, m, "first", t.TempDir(), "")
	submitFormSpawn(t, m, "job", t.TempDir())
	target := m.railSelection()
	for _, kind := range []uirail.ActionKind{uirail.Focus, uirail.Attach, uirail.Kill, uirail.Archive, uirail.Delete, uirail.Restart, uirail.Revive, uirail.Fork, uirail.RenameAction, uirail.MoveToGroup, uirail.NewTerminal, uirail.OpenEditor, uirail.OpenReview, uirail.CopyReply} {
		m.runRailIntent(uirail.Intent{Kind: kind, Target: target})
		if !m.listClear() || m.errBar.text != "" {
			t.Fatalf("action %v on a creating row: screen %v, status %q", kind, m.screenID(), m.errBar.text)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.railMutationPending() || m.errBar.text != "" {
		t.Fatalf("a creating row was reordered, status %q", m.errBar.text)
	}
}

func TestTheSelectionStaysWhereTheUserPutsIt(t *testing.T) {
	for _, moved := range []bool{false, true} {
		m := buildModel(t)
		createSession(t, m, "first", t.TempDir(), "")
		cmd := submitFormSpawn(t, m, "job", t.TempDir())
		want := "job"
		if moved {
			m.selectSessionRow(t, "first")
			want = "first"
		}
		m.applyCmd(t, cmd)
		if sess, ok := m.selected(); !ok || sess.Name != want {
			t.Fatalf("moved %v: selected %q, want %q", moved, sess.Name, want)
		}
		if queuedSpawns(m) != 0 || len(m.ledger.parked) != 0 {
			t.Fatalf("left behind: %d rows, %d forms", queuedSpawns(m), len(m.ledger.parked))
		}
	}
}

func TestAnotherSessionCanBeStartedWhileOneIsCreated(t *testing.T) {
	m := buildModel(t)
	testenv.Must(t, m.services.store.CreateGroup("work", t.TempDir()))
	m.applyCmd(t, m.refreshCmd())
	m.selectGroupRow(t, "work")
	first := submitFormSpawn(t, m, "one", t.TempDir())
	m.openForm()
	if m.form().Name() != "" || m.form().GroupPath() != "work" {
		t.Fatalf("second form: name %q group %q, want an empty one in work", m.form().Name(), m.form().GroupPath())
	}
	m.form().SetName("two")
	m.form().SetDir(t.TempDir())
	m.submitForm()
	if queuedSpawns(m) != 2 {
		t.Fatalf("creating rows = %d, want 2", queuedSpawns(m))
	}
	m.applyCmd(t, first)
	if names := sessionNames(m); len(names) != 2 {
		t.Fatalf("sessions = %q, want both", names)
	}
}

func TestAFailedSpawnReopensItsDraftOnTheList(t *testing.T) {
	m := buildModel(t)
	cmd := submitFormSpawn(t, m, "job", "/no/such/directory")
	m.applyTestMsg(t, cmd())
	if !formOpen(m) || m.form().Name() != "job" || m.errBar.text == "" || queuedSpawns(m) != 0 {
		t.Fatalf("open %v, status %q, rows %d", formOpen(m), m.errBar.text, queuedSpawns(m))
	}
	m.form().SetDir(t.TempDir())
	_, cmd = m.submitForm()
	m.applyCmd(t, cmd)
	requireSpawned(t, m, "job")
}

func TestAFailedSpawnWaitsWhileTheUserIsElsewhere(t *testing.T) {
	m := buildModel(t)
	cmd := submitFormSpawn(t, m, "job", "/no/such/directory")
	m.openForm()
	m.form().SetName("other")
	m.applyTestMsg(t, cmd())
	if m.form().Name() != "other" || !strings.Contains(m.errBar.text, "reopens the draft") {
		t.Fatalf("form %q, status %q; want the open form left alone", m.form().Name(), m.errBar.text)
	}
	pressKey(m, tea.KeyEsc)
	m.openForm()
	if m.form().Name() != "job" {
		t.Fatalf("New Session opened %q, want the failed draft", m.form().Name())
	}
	pressKey(m, tea.KeyEsc)
	m.openForm()
	if m.form().Name() != "" {
		t.Fatalf("a dismissed draft came back as %q", m.form().Name())
	}
}

func TestARemoteSpawnHandsItsRowToTheSession(t *testing.T) {
	for _, attention := range []bool{false, true} {
		testRemoteHandoff(t, attention)
	}
}

func testRemoteHandoff(t *testing.T, attention bool) {
	t.Helper()
	m := connectedModel(t, &fakeSSH{})
	m.rail.Focus(boxGroup)
	m.openForm()
	m.form().SetName("job")
	m.submitForm()
	m.rail.SetFilteringAttention(attention)
	call := m.effects.Remote.Active.Request.(uilink.Call)
	m.effects.Remote.Active = nil
	m.applyRemoteCall(call, uilink.Result{Session: sessioncmd.Session{ID: "s9", Name: "job", Tool: "claude", Group: "web", Status: "starting"}}, nil)
	if got := m.railSelection(); got != (uirail.Selection{Kind: uirail.SessionRow, SessionID: "s9", Group: "web", Host: "box"}) {
		t.Fatalf("attention filter %v: selected %+v, want the new session", attention, got)
	}
}

func TestAFailedRemoteSpawnReopensItsDraft(t *testing.T) {
	fake := &fakeSSH{}
	m := connectedModel(t, fake)
	m.rail.Focus(boxGroup)
	m.openForm()
	m.form().SetName("job")
	_, cmd := m.submitForm()
	fake.stderr, fake.code = "no such CLI", 1
	m.runRemoteCmd(t, cmd)
	if !formOpen(m) || m.form().Name() != "job" || !m.form().Remote.On() || m.errBar.text == "" {
		t.Fatalf("open %v, status %q", formOpen(m), m.errBar.text)
	}
}

func TestQuickPromptIsNotSentToACreatingRow(t *testing.T) {
	m := buildModel(t)
	submitFormSpawn(t, m, "job", t.TempDir())
	m.openQuickMode()
	m.quick().Input.SetValue("hello")
	m.handleQuickKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.quick().Input.Value() != "hello" || m.errBar.text != "job is still being created" {
		t.Fatalf("bar %q, status %q", m.quick().Input.Value(), m.errBar.text)
	}
	for _, job := range m.effects.Main.Pending {
		if _, spawn := job.Request.(uilaunch.Request); spawn {
			t.Fatal("the prompt started another session")
		}
	}
}

func TestEnterPicksASavedPromptOverACreatingRow(t *testing.T) {
	m := buildModel(t)
	submitFormSpawn(t, m, "job", t.TempDir())
	m.openQuickMode()
	m.quick().Input.SetValue("hello")
	m.handleQuickKey(tea.KeyMsg{Type: tea.KeyCtrlO})
	m.quick().LoadSaved([]spawn.Saved{{Name: "reviewer", Text: "review"}}, nil)
	m.handleQuickKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.quick().SavedOpen() || m.errBar.text != "" {
		t.Fatalf("saved list open %v, status %q", m.quick().SavedOpen(), m.errBar.text)
	}
}

func TestAReopenedDraftTakesModelsReadWhileItWasAway(t *testing.T) {
	m := buildModel(t)
	answered(m, claudeLike, catalog.Catalog{})
	key := uilaunch.CatalogKey{Tool: "claude"}
	m.ledger.spawner.Catalogs[key] = &uilaunch.CatalogState{Loading: true}
	m.settings.Cache.ApplyValues([]uisettings.Value{{Key: "choice.claude", Value: `{"Model":"opus"}`}})
	openFormOnClaude(t, m)
	m.form().SetName("job")
	m.form().SetDir("/no/such/directory")
	_, cmd := m.submitForm()
	m.ledger.spawner.Catalogs[key] = &uilaunch.CatalogState{Cat: claudeAnswer, Loaded: true}
	m.fitChoices()
	m.applyTestMsg(t, cmd())
	if got := m.form().Choice().Model(); got != "opus" {
		t.Fatalf("the reopened draft shows model %q, want the kept opus", got)
	}
}
