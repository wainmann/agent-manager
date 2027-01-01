package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/diff"
	"github.com/YoanWai/agent-manager/internal/git"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	uirail "github.com/YoanWai/agent-manager/internal/ui/rail"
	uireview "github.com/YoanWai/agent-manager/internal/ui/review"
	uistartup "github.com/YoanWai/agent-manager/internal/ui/startup"
	"github.com/charmbracelet/x/ansi"
)

func TestStartupTickRunsWhileBooting(t *testing.T) {
	m := &Model{startup: startupState{Booting: true}}
	if cmd := m.startStartupTick(); cmd == nil || !m.startup.Animating {
		t.Fatal("boot should start the loader tick")
	}
	m.startup.Booting = false
	_, cmd := m.Update(uistartup.TickMsg{})
	if cmd != nil || m.startup.Animating {
		t.Fatal("loader tick kept running after boot settled")
	}
}

func TestFirstRefreshClearsBootLoader(t *testing.T) {
	m := &Model{startup: startupState{Booting: true}}
	updated, _ := m.Update(refreshMsg{listedAt: m.freshListingAt()})
	got := updated.(*Model)
	if got.startup.Booting {
		t.Fatal("the first poller pass should end boot")
	}
}

func TestStartupTickRunsOnlyWhileAStartingRowIsVisible(t *testing.T) {
	m := &Model{}
	if cmd := m.startStartupTick(); cmd != nil {
		t.Fatal("startup tick began without a starting row")
	}
	m.workspace.sessions = []store.Session{{ID: "starting", Status: status.Starting}}
	m.rebuildRows()
	if cmd := m.startStartupTick(); cmd == nil || !m.startup.Animating {
		t.Fatal("starting row did not begin the startup tick")
	}
	if cmd := m.startStartupTick(); cmd != nil {
		t.Fatal("an active startup tick was scheduled twice")
	}
	setRailSessionStatus(m, "starting", status.Idle)
	_, cmd := m.Update(uistartup.TickMsg{})
	if cmd != nil || m.startup.Animating {
		t.Fatal("startup tick kept running after the starting row settled")
	}
}

func TestStartupTickRunsWhileReviewLoads(t *testing.T) {
	m := &Model{screen: screen{base: baseReview}}
	seedReviewForTest(m, uireview.Target{ID: "review"}, git.ScopeUncommitted, "/repo", diff.Set{}, false)
	if cmd := m.startStartupTick(); cmd == nil || !m.startup.Animating {
		t.Fatal("a loading review should start the loader tick")
	}
	state := m.review.Snapshot()
	m.review.ApplyLoad(uireview.LoadResult{
		TargetID: state.SessionID, Scope: state.Scope, Generation: state.Generation,
		RepoRoot: "/repo", RepoRoots: []string{"/repo"}, Set: diff.Set{}, SavedLoaded: true,
	})
	_, cmd := m.Update(uistartup.TickMsg{})
	if cmd != nil || m.startup.Animating {
		t.Fatal("loader tick kept running after the review load settled")
	}
	seedReviewForTest(m, uireview.Target{ID: "review"}, git.ScopeUncommitted, "/repo", diff.Set{Files: []diff.FileDiff{{File: git.ChangedFile{Path: "main.go"}}}}, true)
	if cmd := m.startStartupTick(); cmd == nil || !m.startup.Animating {
		t.Fatal("an unloaded selected file should start the loader tick")
	}
	seedReviewForTest(m, uireview.Target{ID: "review"}, git.ScopeUncommitted, "/repo", diff.Set{Files: []diff.FileDiff{diff.BuildFile(nil, nil, git.ChangedFile{Path: "main.go"}, git.FileStat{})}}, true)
	_, cmd = m.Update(uistartup.TickMsg{})
	if cmd != nil || m.startup.Animating {
		t.Fatal("loader tick kept running after the selected file loaded")
	}
}

func TestStartupErrorStaysVisibleUntilFirstRefresh(t *testing.T) {
	t.Parallel()
	m := buildModel(t)
	m.startup.Booting = true
	m.Update(errMsg{errors.New("startup poll failed")})
	if !m.startup.Booting {
		t.Fatal("an error before the first refresh must not finish boot")
	}
	if !strings.Contains(ansi.Strip(preparedView(m)), "startup poll failed") {
		t.Fatal("startup error is hidden behind the boot loader")
	}
	m.Update(refreshMsg{listedAt: m.freshListingAt()})
	if m.startup.Booting {
		t.Fatal("the first successful refresh must finish boot")
	}
}

// A settled wordmark keeps a timer alive for the next shimmer, and the
// shimmer message starts the sweep over.
func TestBannerShimmerReArms(t *testing.T) {
	m := &Model{
		startup: startupState{
			BannerPhase: uistartup.Frames,
		},
	}
	if m.bannerTick() == nil {
		t.Fatal("a settled banner should wait for the next shimmer, not stop")
	}
	updated, cmd := m.Update(uistartup.BannerShimmerMsg{})
	m = updated.(*Model)
	if m.startup.BannerPhase != 0 {
		t.Fatalf("shimmer should restart the sweep, phase = %d", m.startup.BannerPhase)
	}
	if cmd == nil {
		t.Fatal("a restarted sweep must schedule its frames")
	}
}

func TestStartingSessionGlyphMovesOnTheStartupTick(t *testing.T) {
	for _, tool := range []string{"agent", "shell"} {
		m := previewModel(status.Starting, blankCapture)
		selected := railSelectedSession(m)
		setRailSessionTool(m, selected.ID, tool)
		m.services.cfg.Tools = map[string]config.Tool{"shell": {}}
		first := ansi.Strip(m.sessionGlyph(railSelectedSession(m)))
		m.Update(uistartup.TickMsg{})
		second := ansi.Strip(m.sessionGlyph(railSelectedSession(m)))
		if first == second {
			t.Fatalf("starting %s glyph stayed on %q", tool, first)
		}
		if second == m.glyphs().ShellGlyph {
			t.Fatal("starting shell used the resting shell glyph")
		}
	}
}

// A working row's dot turns on the tick even after the agent drew a reply line
// to quote, which used to stop the tick and leave the row looking hung.
func TestWorkingSessionGlyphMovesOnTheTickWithAReplyLine(t *testing.T) {
	m := previewModel(status.Working, blankCapture)
	m.workspace.paneLines = map[string]string{"boot": "Running tests…"}
	m.rebuildRows()
	if !m.needsLoaderTick() {
		t.Fatal("a working row with a reply line did not keep the tick alive")
	}
	first := ansi.Strip(m.sessionGlyph(railSelectedSession(m)))
	m.Update(uistartup.TickMsg{})
	second := ansi.Strip(m.sessionGlyph(railSelectedSession(m)))
	if first == second {
		t.Fatalf("working glyph stayed on %q", first)
	}
	if second == m.glyphs().StatusGlyph(status.Working) {
		t.Fatal("working glyph never left its resting frame")
	}
}

// A rail decision that brings a working row into view, as an unfold or a
// filter does, starts the dot's tick without waiting for the next poll; a
// decision that changes nothing still asks for no command.
func TestRailDecisionStartsTheWorkingTick(t *testing.T) {
	m := previewModel(status.Working, blankCapture)
	m.rebuildRows()
	m.startup.Animating = false
	if !m.rail.HasStatus(status.Working) {
		t.Fatal("test setup: the rail should hold a working row")
	}
	if _, cmd := m.applyRailDecision(uirail.Decision{}); cmd != nil {
		t.Fatal("an empty rail decision returned a command")
	}
	updated, cmd := m.applyRailDecision(uirail.Decision{Mutations: []uirail.Mutation{{Kind: uirail.SaveCollapsed}}})
	*m = *updated.(*Model)
	if !m.startup.Animating || cmd == nil {
		t.Fatal("a rail decision with a working row in view did not start the tick")
	}
}

// A working row alone earns the slower working frame time; a starting row or
// the boot ring still runs at the startup rate, so its spinner stays smooth.
func TestWorkingTickRunsAtTheSlowerWorkingRate(t *testing.T) {
	host := func(m *Model) startupRoot { return startupRoot{m} }
	m := previewModel(status.Working, blankCapture)
	m.workspace.paneLines = map[string]string{"boot": "Running tests…"}
	m.rebuildRows()
	if got := host(m).TickInterval(); got != uistartup.WorkingInterval {
		t.Fatalf("working-only interval = %v, want %v", got, uistartup.WorkingInterval)
	}
	setRailSessionStatus(m, "boot", status.Starting)
	if got := host(m).TickInterval(); got != uistartup.LoaderInterval {
		t.Fatalf("interval with a starting row = %v, want %v", got, uistartup.LoaderInterval)
	}
	setRailSessionStatus(m, "boot", status.Working)
	m.startup.Booting = true
	if got := host(m).TickInterval(); got != uistartup.LoaderInterval {
		t.Fatalf("interval while booting = %v, want %v", got, uistartup.LoaderInterval)
	}
}

func TestBootShowsFullScreenRing(t *testing.T) {
	m := shotModel()
	m.startup.Booting = true
	body := ansi.Strip(preparedView(m))
	if strings.Contains(body, "add-rate-limiting") {
		t.Fatalf("boot should hide the list:\n%s", body)
	}
	if !strings.Contains(body, "loading") {
		t.Fatalf("boot should be the preview ring, got:\n%s", body)
	}
	m.startup.Booting = false
	body = ansi.Strip(preparedView(m))
	if !strings.Contains(body, "add-rate-limiting") {
		t.Fatalf("after boot the list should show:\n%s", body)
	}
}
