package panes

import (
	"errors"
	"testing"

	"github.com/YoanWai/agent-manager/internal/tmux"
	uigeometry "github.com/YoanWai/agent-manager/internal/ui/geometry"
)

type fakeStore struct {
	settings map[string]string
	readErr  error
	writeErr error
	panes    [][2]int
	paneErr  error
}

func (s *fakeStore) Setting(key string) (string, error) {
	if s.readErr != nil {
		return "", s.readErr
	}
	return s.settings[key], nil
}

func (s *fakeStore) SetSetting(key, value string) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	if s.settings == nil {
		s.settings = map[string]string{}
	}
	s.settings[key] = value
	return nil
}

func (s *fakeStore) SetPaneSize(width, height int) error {
	if s.paneErr != nil {
		return s.paneErr
	}
	s.panes = append(s.panes, [2]int{width, height})
	return nil
}

type fakeDriver struct {
	sizes map[string][2]int
	fails map[string]bool
}

func (d *fakeDriver) Resize(id string, width, height int) error {
	if d.fails[id] {
		return errors.New("no such session")
	}
	if d.sizes == nil {
		d.sizes = map[string][2]int{}
	}
	d.sizes[id] = [2]int{width, height}
	return nil
}

type fakeRoot struct {
	fits     map[string]bool
	queued   []Resize
	saves    []string
	nextID   uint64
	err      string
	reported []string
}

func (r *fakeRoot) FitsHeight(tool string) bool { return r.fits[tool] }
func (r *fakeRoot) Queue(request Resize)        { r.queued = append(r.queued, request) }
func (r *fakeRoot) SaveSplitRatio(value string) uint64 {
	r.saves = append(r.saves, value)
	r.nextID++
	return r.nextID
}
func (r *fakeRoot) ReportErr(text string) { r.reported = append(r.reported, text); r.err = text }
func (r *fakeRoot) ClearErr()             { r.err = "" }
func (r *fakeRoot) ErrorIs(text string) bool {
	return r.err == text
}

func TestLoadFallsBackForUnreadableOrUnusableRatios(t *testing.T) {
	if got := Load(&fakeStore{readErr: errors.New("locked")}); got != uigeometry.DefaultSplitRatio {
		t.Fatalf("unreadable row gave %v, want the default", got)
	}
	if got := Load(&fakeStore{settings: map[string]string{uigeometry.SplitRatioSetting: "0.42"}}); got != 0.42 {
		t.Fatalf("stored ratio gave %v, want 0.42", got)
	}
	if got := Load(&fakeStore{settings: map[string]string{uigeometry.SplitRatioSetting: "nope"}}); got != uigeometry.DefaultSplitRatio {
		t.Fatalf("garbage ratio gave %v, want the default", got)
	}
}

func TestSaveRatioWrapsAStoreFailure(t *testing.T) {
	store := &fakeStore{writeErr: errors.New("database is locked")}
	if err := SaveRatio(store, "0.4"); err == nil || err.Error() != "save split ratio: database is locked" {
		t.Fatalf("err = %v", err)
	}
	if ErrNoStore == nil || ErrNoStore.Error() != "save split ratio: store is unavailable" {
		t.Fatalf("ErrNoStore = %v", ErrNoStore)
	}
	if err := SaveRatio(&fakeStore{}, "0.42"); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func TestPersistCapturesFourDecimals(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{}
	p.Persist(root, 0.41666)
	if len(root.saves) != 1 || root.saves[0] != "0.4167" {
		t.Fatalf("saves = %v, want one 0.4167", root.saves)
	}
	if p.SaveID != root.nextID {
		t.Fatalf("SaveID = %d, want the newest job %d", p.SaveID, root.nextID)
	}
}

func TestApplySplitIgnoresOlderSavesAndOtherFeaturesText(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{SaveID: 2}

	p.ApplySplit(root, 1, errors.New("save split ratio: database is locked"))
	if root.err != "" {
		t.Fatalf("an older save wrote %q", root.err)
	}

	p.ApplySplit(root, 2, errors.New("save split ratio: database is locked"))
	if root.err != "save split ratio: database is locked" {
		t.Fatalf("the newest save left %q", root.err)
	}

	root.err = "another operation failed"
	p.SaveID = 3
	p.ApplySplit(root, 3, nil)
	if root.err != "another operation failed" {
		t.Fatalf("a split success erased unrelated status %q", root.err)
	}

	p.SaveID = 4
	p.ApplySplit(root, 4, errors.New("save split ratio: disk full"))
	p.SaveID = 5
	p.ApplySplit(root, 5, nil)
	if root.err != "" || p.SaveError != "" {
		t.Fatalf("a success after this adapter's failure left %q / %q", root.err, p.SaveError)
	}
}

func TestApplyRecordsTheBoxAPassLanded(t *testing.T) {
	p := &Panes{}
	p.Apply(Result{Publish: [2]int{80, 20}, Resized: []PaneResize{{ID: "a", Size: [2]int{40, 20}}}})
	if p.LastSizes["a"] != [2]int{40, 20} || p.Published != [2]int{80, 20} {
		t.Fatalf("cache = %v / %v", p.LastSizes, p.Published)
	}
	p.Apply(Result{})
	if p.LastSizes["a"] != [2]int{40, 20} || p.Published != [2]int{80, 20} {
		t.Fatalf("an empty result cleared the cache: %v / %v", p.LastSizes, p.Published)
	}
}

func TestQueueAllPinsOnlyWhatMoved(t *testing.T) {
	root := &fakeRoot{fits: map[string]bool{}}
	p := &Panes{}
	sessions := []Session{{ID: "a", Tool: "codex"}, {ID: "b", Tool: "claude"}, {ID: "gone", Archived: true}}
	panes := map[string]tmux.Pane{"a": {PID: 1}, "b": {PID: 2, AltScreen: true}}

	p.QueueAll(root, Box{Width: 40, Height: 20}, sessions, panes)
	if len(root.queued) != 1 || len(root.queued[0].Targets) != 2 {
		t.Fatalf("first pass queued %+v, want both live sessions", root.queued)
	}
	root.queued = nil
	p.Apply(Result{Resized: []PaneResize{{ID: "a", Size: [2]int{40, 20}}, {ID: "b", Size: [2]int{40, 20}}}})

	p.QueueAll(root, Box{Width: 40, Height: 20}, sessions, panes)
	if len(root.queued) != 0 {
		t.Fatalf("an unchanged box queued %+v", root.queued)
	}
}

func TestQueueAllKeepsATallerPaneForScrolledTools(t *testing.T) {
	root := &fakeRoot{fits: map[string]bool{}}
	p := &Panes{LastSizes: map[string][2]int{"a": {40, 30}, "b": {40, 30}}}
	panes := map[string]tmux.Pane{"a": {PID: 1}, "b": {PID: 2, AltScreen: true}}

	p.QueueAll(root, Box{Width: 40, Height: 20}, []Session{{ID: "a", Tool: "codex"}, {ID: "b", Tool: "codex", AltScreen: true}}, panes)
	if len(root.queued) != 1 {
		t.Fatalf("queued %+v, want the alternate-screen pane", root.queued)
	}
	targets := root.queued[0].Targets
	if len(targets) != 1 || targets[0].ID != "b" || targets[0].Size != [2]int{40, 20} {
		t.Fatalf("targets = %+v, want b at the box", targets)
	}
}

func TestQueueAllFollowsTheBoxDownForFittingTools(t *testing.T) {
	root := &fakeRoot{fits: map[string]bool{"claude": true}}
	p := &Panes{LastSizes: map[string][2]int{"a": {40, 30}}}
	panes := map[string]tmux.Pane{"a": {PID: 1}}

	p.QueueAll(root, Box{Width: 40, Height: 20}, []Session{{ID: "a", Tool: "claude"}}, panes)
	if len(root.queued) != 1 || root.queued[0].Targets[0].Size != [2]int{40, 20} {
		t.Fatalf("queued %+v, want the fitting tool down to the box", root.queued)
	}
}

func TestQueueAllSkipsTheFullFocusSession(t *testing.T) {
	root := &fakeRoot{fits: map[string]bool{}}
	p := &Panes{}
	p.QueueAll(root, Box{Width: 40, Height: 20, FullFocusID: "a"},
		[]Session{{ID: "a", Tool: "codex"}}, map[string]tmux.Pane{"a": {PID: 1}})
	if len(root.queued) != 0 {
		t.Fatalf("the full focus session was resized to the preview box: %+v", root.queued)
	}
}

func TestPinFullFocusKeepsATallerPane(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{LastSizes: map[string][2]int{"a": {100, 40}}}
	p.PinFullFocus(root, "a", 100, 30)
	if len(root.queued) != 0 {
		t.Fatalf("a taller pane was shrunk: %+v", root.queued)
	}
	p.PinFullFocus(root, "a", 100, 45)
	if len(root.queued) != 1 || root.queued[0].Targets[0].Size != [2]int{100, 45} {
		t.Fatalf("queued %+v, want the taller body", root.queued)
	}
}

func TestMarkFreshOWesAnExactPinAndSeedLeavesItOwed(t *testing.T) {
	p := &Panes{}
	p.MarkFresh("a")
	if p.LastSizes["a"] != [2]int{0, 0} {
		t.Fatalf("fresh pane cached %v", p.LastSizes["a"])
	}
	p.Seed(map[string]tmux.Pane{"a": {Width: 200, Height: 50, PID: 9}})
	if p.LastSizes["a"] != [2]int{0, 0} {
		t.Fatalf("seed adopted a window the manager never sized: %v", p.LastSizes["a"])
	}
}

func TestSeedAdoptsUnsizedPanesAndSplitWindows(t *testing.T) {
	p := &Panes{LastSizes: map[string][2]int{"adopted": {0, 0}}}
	delete(p.LastSizes, "adopted")
	p.Seed(map[string]tmux.Pane{
		"adopted": {Width: 200, Height: 50, PID: 1},
		"split":   {Width: 90, Height: 30, Panes: 2, PID: 2},
	})
	if p.LastSizes["adopted"] != [2]int{200, 50} || p.LastSizes["split"] != [2]int{90, 30} {
		t.Fatalf("cache = %v", p.LastSizes)
	}

	sized := &Panes{LastSizes: map[string][2]int{"kept": {40, 20}}}
	sized.Seed(map[string]tmux.Pane{"kept": {Width: 120, Height: 40, PID: 3}})
	if sized.LastSizes["kept"] != [2]int{40, 20} {
		t.Fatalf("drift the manager did not cause was taken: %v", sized.LastSizes["kept"])
	}
}

func TestMarkReplacedFreshSpotsAJobChange(t *testing.T) {
	p := &Panes{LastSizes: map[string][2]int{"a": {40, 20}, "b": {40, 20}}, LastPIDs: map[string]int{"a": 7, "b": 8}}
	p.MarkReplacedFresh(map[string]tmux.Pane{"a": {PID: 7}, "b": {PID: 9}})
	if p.LastSizes["a"] != [2]int{40, 20} {
		t.Fatalf("an unchanged pane lost its size: %v", p.LastSizes["a"])
	}
	if p.LastSizes["b"] != [2]int{0, 0} {
		t.Fatalf("a replaced pane kept the old window's size: %v", p.LastSizes["b"])
	}
}

func TestForgetDropsTheCachedSize(t *testing.T) {
	p := &Panes{LastSizes: map[string][2]int{"a": {40, 20}}}
	p.Forget("a")
	if _, ok := p.LastSizes["a"]; ok {
		t.Fatal("forget left the cache entry")
	}
}

func TestPublishRecordsTheBoxOnce(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{}
	p.Publish(root, 0, 20)
	p.Publish(root, 80, 20)
	p.Apply(Result{Publish: [2]int{80, 20}})
	p.Publish(root, 80, 20)
	if len(root.queued) != 1 || root.queued[0].Publish != [2]int{80, 20} {
		t.Fatalf("queued %+v, want one publish", root.queued)
	}
}

func TestRunPublishesThenPinsThroughTheReflow(t *testing.T) {
	store := &fakeStore{}
	driver := &fakeDriver{fails: map[string]bool{"b": true}}
	result, err := Run(store, driver, nil, Resize{
		Publish: [2]int{80, 20},
		Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}, {ID: "b", Size: [2]int{40, 20}}},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.panes) != 1 || store.panes[0] != [2]int{80, 20} {
		t.Fatalf("published %+v", store.panes)
	}
	if result.Publish != [2]int{80, 20} || len(result.Resized) != 1 || result.Resized[0].ID != "a" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunLeavesThePanesAloneWhenTheStoreRefusesTheBox(t *testing.T) {
	driver := &fakeDriver{}
	_, err := Run(&fakeStore{paneErr: errors.New("locked")}, driver, nil, Resize{
		Publish: [2]int{80, 20},
		Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}},
	})
	if err == nil {
		t.Fatal("a refused box should fail the run")
	}
	if len(driver.sizes) != 0 {
		t.Fatalf("panes were pinned anyway: %v", driver.sizes)
	}
}

type fakeReflower struct {
	ids  []string
	err  error
	runs int
}

func (r *fakeReflower) ReflowSessions(ids []string, reflow func()) error {
	r.ids, r.runs = ids, r.runs+1
	if r.err != nil {
		return r.err
	}
	reflow()
	return nil
}

func TestRunHoldsThePollMutexWhileItPins(t *testing.T) {
	reflower := &fakeReflower{}
	if _, err := Run(&fakeStore{}, &fakeDriver{}, reflower, Resize{Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}}}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if reflower.runs != 1 || len(reflower.ids) != 1 || reflower.ids[0] != "a" {
		t.Fatalf("reflow = %+v", reflower)
	}
}

func TestEffectiveDropsWhatIsAlreadyQueued(t *testing.T) {
	queued := []Resize{{Publish: [2]int{80, 20}, Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}}}}
	request := Effective(Resize{Publish: [2]int{80, 20}, Targets: []PaneResize{
		{ID: "a", Size: [2]int{40, 20}},
		{ID: "b", Size: [2]int{40, 20}},
	}}, queued)
	if request.Publish != [2]int{} || len(request.Targets) != 1 || request.Targets[0].ID != "b" {
		t.Fatalf("effective = %+v", request)
	}
	if !Effective(Resize{Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}}}, queued).Empty() {
		t.Fatal("an already queued target was not dropped")
	}
}

func TestMergeFoldsTargetsAndTakesTheNewerBox(t *testing.T) {
	previous := Resize{Publish: [2]int{80, 20}, Targets: []PaneResize{{ID: "a", Size: [2]int{40, 20}}}}
	merged := Merge(previous, Resize{Publish: [2]int{90, 25}, Targets: []PaneResize{
		{ID: "a", Size: [2]int{40, 25}},
		{ID: "b", Size: [2]int{40, 25}},
	}})
	if len(merged.Targets) != 2 || merged.Targets[0].ID != "a" || merged.Targets[0].Size != [2]int{40, 25} {
		t.Fatalf("merged targets = %+v", merged.Targets)
	}
	if merged.Publish != [2]int{90, 25} {
		t.Fatalf("merged publish = %v", merged.Publish)
	}
	if len(previous.Targets) != 1 || previous.Targets[0].Size != [2]int{40, 20} {
		t.Fatalf("merge mutated the queued request: %+v", previous.Targets)
	}
}

func TestQueueAllSkipsAttachedSinglePaneAndRepinsAfterDetach(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tool     string
		fits     bool
		initial  [2]int
		box      Box
		attached tmux.Pane
		want     [2]int
	}{
		{
			name:     "changed box",
			tool:     "claude",
			fits:     true,
			initial:  [2]int{80, 24},
			box:      Box{Width: 100, Height: 30},
			attached: tmux.Pane{PID: 1, Width: 140, Height: 39, Panes: 1, Attached: true},
			want:     [2]int{100, 30},
		},
		{
			name:     "unchanged box fitting tool shrinks to box",
			tool:     "claude",
			fits:     true,
			initial:  [2]int{80, 24},
			box:      Box{Width: 80, Height: 24},
			attached: tmux.Pane{PID: 1, Width: 140, Height: 39, Panes: 1, Attached: true},
			want:     [2]int{80, 24},
		},
		{
			name:     "non-fitting tool preserves taller retained height",
			tool:     "codex",
			fits:     false,
			initial:  [2]int{80, 40},
			box:      Box{Width: 80, Height: 24},
			attached: tmux.Pane{PID: 1, Width: 140, Height: 30, Panes: 1, Attached: true},
			want:     [2]int{80, 40},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &fakeRoot{fits: map[string]bool{tc.tool: tc.fits}}
			p := &Panes{LastSizes: map[string][2]int{"a": tc.initial}}
			sessions := []Session{{ID: "a", Tool: tc.tool}}

			// While an interactive client is attached: skip without queueing a
			// resize, keep LastSizes intact, and record an attach invalidation.
			p.QueueAll(root, tc.box, sessions, map[string]tmux.Pane{"a": tc.attached})
			if len(root.queued) != 0 {
				t.Fatalf("queued resize for attached session: %+v", root.queued)
			}
			if got := p.LastSizes["a"]; got != tc.initial {
				t.Fatalf("LastSizes[a] = %v while attached, want %v", got, tc.initial)
			}

			// A late resize result queued before attachment (Gen 0) must not
			// clear the attach invalidation or overwrite LastSizes.
			p.Apply(Result{Resized: []PaneResize{{ID: "a", Size: [2]int{tc.box.Width, tc.box.Height}, Gen: 0}}})
			if got := p.LastSizes["a"]; got != tc.initial {
				t.Fatalf("late pre-attach Apply overwrote LastSizes[a] = %v, want %v", got, tc.initial)
			}

			// Once the client detaches, the next pass queues the pin carrying
			// the invalidation generation so its Apply clears the owed pin.
			detached := tc.attached
			detached.Attached = false
			p.QueueAll(root, tc.box, sessions, map[string]tmux.Pane{"a": detached})
			if len(root.queued) != 1 || len(root.queued[0].Targets) != 1 || root.queued[0].Targets[0].Size != tc.want {
				t.Fatalf("after detach, queued = %+v, want %v", root.queued, tc.want)
			}
			res, err := Run(&fakeStore{}, &fakeDriver{}, nil, root.queued[0])
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			p.Apply(res)
			if got := p.LastSizes["a"]; got != tc.want {
				t.Fatalf("after post-detach Apply, LastSizes[a] = %v, want %v", got, tc.want)
			}
			// A subsequent pass with no further change queues nothing.
			p.QueueAll(root, tc.box, sessions, map[string]tmux.Pane{"a": detached})
			if len(root.queued) != 1 {
				t.Fatalf("queued duplicate resize after post-detach pin: %+v", root.queued)
			}
		})
	}
}

func TestPinFullFocusRepinPreservesTallerCachedHeight(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{LastSizes: map[string][2]int{"a": {100, 40}}}
	// Record an attach invalidation via QueueAll while attached.
	p.QueueAll(root, Box{Width: 40, Height: 20, FullFocusID: "a", FullFocusWidth: 100, FullFocusHeight: 30},
		[]Session{{ID: "a", Tool: "codex"}},
		map[string]tmux.Pane{"a": {PID: 1, Width: 140, Height: 35, Panes: 1, Attached: true}})
	if len(root.queued) != 0 {
		t.Fatalf("queued while attached: %+v", root.queued)
	}

	// Re-pinning to a shorter height keeps the cached taller height.
	p.PinFullFocus(root, "a", 100, 30)
	if len(root.queued) != 1 || len(root.queued[0].Targets) != 1 ||
		root.queued[0].Targets[0].Size != [2]int{100, 40} || root.queued[0].Targets[0].Gen == 0 {
		t.Fatalf("queued = %+v, want [100 40] with non-zero Gen", root.queued)
	}

	// Re-pinning to a taller height grows to the requested height.
	root.queued = nil
	p.PinFullFocus(root, "a", 100, 50)
	if len(root.queued) != 1 || len(root.queued[0].Targets) != 1 ||
		root.queued[0].Targets[0].Size != [2]int{100, 50} || root.queued[0].Targets[0].Gen == 0 {
		t.Fatalf("queued = %+v, want [100 50] with non-zero Gen", root.queued)
	}
}

func TestQueueAllRepinsFullFocusSessionAfterDetach(t *testing.T) {
	root := &fakeRoot{}
	p := &Panes{LastSizes: map[string][2]int{"a": {120, 35}}}
	sessions := []Session{{ID: "a", Tool: "codex"}}
	box := Box{Width: 40, Height: 20, FullFocusID: "a", FullFocusWidth: 120, FullFocusHeight: 35}

	// While an interactive client is attached to the full-focus session,
	// QueueAll skips resizing and records an attach invalidation.
	p.QueueAll(root, box, sessions, map[string]tmux.Pane{"a": {PID: 1, Width: 140, Height: 40, Panes: 1, Attached: true}})
	if len(root.queued) != 0 {
		t.Fatalf("queued while attached: %+v", root.queued)
	}

	// Once detached, QueueAll re-pins the session to its full-focus body
	// rather than the preview box.
	p.QueueAll(root, box, sessions, map[string]tmux.Pane{"a": {PID: 1, Width: 140, Height: 40, Panes: 1, AutoSized: true}})
	if len(root.queued) != 1 || len(root.queued[0].Targets) != 1 ||
		root.queued[0].Targets[0].Size != [2]int{120, 35} || root.queued[0].Targets[0].Gen == 0 {
		t.Fatalf("after detach, queued = %+v, want full-focus [120 35] with non-zero Gen", root.queued)
	}
	res, err := Run(&fakeStore{}, &fakeDriver{}, nil, root.queued[0])
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	p.Apply(res)

	// Once manual sizing is restored, a later pass queues nothing.
	root.queued = nil
	p.QueueAll(root, box, sessions, map[string]tmux.Pane{"a": {PID: 1, Width: 120, Height: 35, Panes: 1}})
	if len(root.queued) != 0 {
		t.Fatalf("queued duplicate full-focus resize: %+v", root.queued)
	}

	// An external attach+detach between polls (AutoSized true, Gen 0) also
	// re-pins the full-focus session.
	p.QueueAll(root, box, sessions, map[string]tmux.Pane{"a": {PID: 1, Width: 140, Height: 40, Panes: 1, AutoSized: true}})
	if len(root.queued) != 1 || len(root.queued[0].Targets) != 1 || root.queued[0].Targets[0].Size != [2]int{120, 35} {
		t.Fatalf("between-poll attach queued = %+v, want full-focus [120 35]", root.queued)
	}
}

func TestQueueAllRepinsAutoSizedWindowAfterBetweenPollAttach(t *testing.T) {
	root := &fakeRoot{fits: map[string]bool{"claude": true}}
	p := &Panes{LastSizes: map[string][2]int{"auto": {80, 24}, "manual": {80, 24}, "tall": {80, 24}}}
	sessions := []Session{
		{ID: "auto", Tool: "claude"},
		{ID: "manual", Tool: "claude"},
		{ID: "tall", Tool: "codex"},
	}
	panes := map[string]tmux.Pane{
		"auto":   {PID: 1, Width: 140, Height: 39, Panes: 1, AutoSized: true},
		"manual": {PID: 2, Width: 100, Height: 30, Panes: 1, AutoSized: false},
		"tall":   {PID: 3, Width: 140, Height: 36, Panes: 1, AutoSized: true},
	}

	p.QueueAll(root, Box{Width: 80, Height: 24}, sessions, panes)
	if len(root.queued) != 1 {
		t.Fatalf("queued = %+v, want 1 batch", root.queued)
	}
	got := map[string][2]int{}
	for _, target := range root.queued[0].Targets {
		got[target.ID] = target.Size
	}
	if len(got) != 2 || got["auto"] != [2]int{80, 24} || got["tall"] != [2]int{80, 36} {
		t.Fatalf("targets = %v, want auto=[80 24], tall=[80 36], and manual skipped", got)
	}
}
