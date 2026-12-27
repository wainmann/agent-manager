package execution

import (
	"fmt"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/clis"
	"github.com/YoanWai/agent-manager/internal/lifecyclehook"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// hookLine is the status line a launch's hooks write when they name what
// they speak for: the state, the conversation and the launch.
func hookLine(state, conversation string, launchedAt time.Time) string {
	return fmt.Sprintf("%s %s %d", state, conversation, store.LaunchStamp(launchedAt))
}

// resting is a composer waiting for the next prompt under the summary of a
// turn that ended.
const resting = "❯ Say hello.\n\n✻ Crunched for 0s · done 10:36 PM\n\n────\n❯ \n────\n"

// A hook report names the conversation and the launch it speaks for. One
// from a conversation the row has left is not read, and the pane decides.
func TestAStaleHookReportIsLeftToThePane(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	reportThroughHooks(t, m, "claude")
	idle := "❯ \n"
	if got := deriveStatus(t, m, store.Session{ID: "plain", Tool: "claude", Status: status.Idle}, idle, true); got != status.Idle {
		t.Fatalf("an idle composer = %q, want idle", got)
	}
	sess := store.Session{ID: "stale", Name: "stale", Tool: "claude", Cwd: t.TempDir(), Status: status.Starting, AgentSessionID: "conv-b"}
	testenv.Must(t, m.store.CreateSession(sess))
	writeHookStatus(t, m, sess.ID, hookLine(status.Finished, "conv-a", sess.AgentLaunchedAt))
	if got := deriveStatus(t, m, sess, idle, true); got != status.Idle {
		t.Fatalf("another conversation's completion = %q, want the pane's idle", got)
	}
	writeHookStatus(t, m, sess.ID, hookLine(status.Finished, "conv-b", sess.AgentLaunchedAt))
	if got := deriveStatus(t, m, sess, resting, true); got != status.Finished {
		t.Fatalf("the row's own completion = %q, want finished", got)
	}
}

// A revived launch resumes the same conversation, so the conversation alone
// cannot tell the row's reports from the outgoing launch's. A line names
// its launch, and only the row's own is read.
func TestAHookReportFromAReplacedLaunchIsLeftToThePane(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	reportThroughHooks(t, m, "claude")
	launchedAt := time.Now()
	sess := store.Session{ID: "replaced", Tool: "claude", Status: status.Working, AgentSessionID: "conv-a", AgentLaunchedAt: launchedAt}

	writeHookStatus(t, m, sess.ID, hookLine(status.Idle, "conv-a", launchedAt.Add(-time.Minute)))
	if got := deriveStatus(t, m, sess, resting, true); got != status.Finished {
		t.Fatalf("a replaced launch's idle = %q, want the pane's finished", got)
	}
	if accepted, ok := m.poller.statusReports[sess.ID]; ok {
		t.Fatalf("a replaced launch's report was accepted as %+v", accepted)
	}
	writeHookStatus(t, m, sess.ID, hookLine(status.Finished, "conv-a", launchedAt))
	if got := deriveStatus(t, m, sess, resting, true); got != status.Finished {
		t.Fatalf("the row's own completion = %q, want finished", got)
	}
	if accepted := m.poller.statusReports[sess.ID]; accepted.conversation != "conv-a" || accepted.launch == nil || *accepted.launch != store.LaunchStamp(launchedAt) {
		t.Fatalf("accepted report = %+v, want conv-a from launch %d", accepted, store.LaunchStamp(launchedAt))
	}
}

// The row is read again when a report disagrees with the copy the pass
// started from, since another process may have moved it. A deleted row has
// nothing a report speaks for, and a row that cannot be read stops the pass.
func TestAHookReportForADeletedRowFallsBackToThePane(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	reportThroughHooks(t, m, "claude")
	sess := store.Session{ID: "deleted", Tool: "claude", Status: status.Starting, AgentSessionID: "conv-b"}
	writeHookStatus(t, m, sess.ID, hookLine(status.Finished, "conv-a", sess.AgentLaunchedAt))
	if got, err := m.poller.paneVerdict(sess, "❯ \n", true, map[string]uint64{}); err != nil || got != status.Idle {
		t.Fatalf("deleted row verdict = %q, %v; want idle", got, err)
	}

	stored := store.Session{ID: "unreadable", Name: "unreadable", Tool: "claude", Cwd: t.TempDir(), Status: status.Starting, AgentSessionID: "conv-b"}
	testenv.Must(t, m.store.CreateSession(stored))
	writeHookStatus(t, m, stored.ID, hookLine(status.Working, "conv-a", stored.AgentLaunchedAt))
	testenv.Must(t, m.store.Close())
	if _, err := m.poller.paneVerdict(stored, "", true, map[string]uint64{}); err == nil {
		t.Fatal("a report the row cannot be read to place returned no error")
	}
}

// A working report is read for the conversation the row is on, which the
// pass may have moved on to since it read its copy.
func TestAWorkingHookReportSpeaksForTheRowsConversation(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	reportThroughHooks(t, m, "claude")
	stored := store.Session{ID: "current", Name: "current", Tool: "claude", Cwd: t.TempDir(), Status: status.Starting, AgentSessionID: "conv-b", AgentLaunchedAt: time.Now()}
	testenv.Must(t, m.store.CreateSession(stored))
	testenv.Must(t, m.store.SetAgentLaunchedAt(stored.ID, stored.AgentLaunchedAt))
	snapshot := stored
	snapshot.AgentSessionID = "conv-a"
	row, err := m.store.Get(stored.ID)
	testenv.Must(t, err)
	writeHookStatus(t, m, stored.ID, hookLine(status.Working, "conv-b", row.AgentLaunchedAt))
	if got := deriveStatus(t, m, snapshot, "❯ \n", true); got != status.Working {
		t.Fatalf("the current conversation's working report = %q, want working", got)
	}
	if accepted := m.poller.statusReports[snapshot.ID]; accepted.conversation != "conv-b" {
		t.Fatalf("accepted conversation = %q, want conv-b", accepted.conversation)
	}
}

// A status the hooks reported lands with the conversation that report
// named, so an event for the transition carries that conversation and not
// the one the pass read first.
func TestAStatusTheHooksReportedEmitsTheAcceptedConversation(t *testing.T) {
	m := buildModel(t)
	createSessionOn(t, m, "hooked-event", "claude-hooked", t.TempDir())
	snapshot := m.sessionRows()[0]
	snapshot.Status = status.Idle
	testenv.Must(t, m.store.UpdateStatus(snapshot.ID, status.Idle))
	testenv.Must(t, m.store.SetAgentSessionID(snapshot.ID, "conv-a"))
	snapshot.AgentSessionID = "conv-a"
	previousFollow := followDuringPoll
	t.Cleanup(func() { followDuringPoll = previousFollow })
	followDuringPoll = func(p *Runner, row *store.Session, agentAlive, paneGone bool) error {
		if row.ID == snapshot.ID {
			if err := p.store.SetAgentSessionID(row.ID, "conv-b"); err != nil {
				return err
			}
		}
		return nil
	}
	writeHookStatus(t, m, snapshot.ID, hookLine(status.Working, "conv-b", snapshot.AgentLaunchedAt))
	rec := &lifecyclehook.Recorder{}
	m.poller.events = rec
	testPollMessage(m.poller.Step())
	for _, event := range rec.Events() {
		if event.Name == lifecyclehook.EventSessionState {
			if event.Session.AgentSessionID != "conv-b" {
				t.Fatalf("emitted conversation = %q, want conv-b", event.Session.AgentSessionID)
			}
			return
		}
	}
	t.Fatalf("no session_state event emitted: %+v", rec.Events())
}

// The accepted conversation is kept for the row's life only: a row seen
// dead is not held back from dead by the conversation an earlier report
// named.
func TestADeathObservationClearsAnEarlierConversationGuard(t *testing.T) {
	m := buildModel(t)
	createSession(t, m, "dead-guard", t.TempDir(), "")
	sess := m.sessionRows()[0]
	testPollMessage(m.poller.Step())
	testenv.Must(t, m.store.SetAgentSessionID(sess.ID, "conv-c"))
	m.poller.statusReports[sess.ID] = reportOrigin{conversation: "conv-b"}
	testenv.Must(t, m.tmux.Kill(sess.ID))
	testPollMessage(m.poller.Step())
	got, err := m.store.Get(sess.ID)
	testenv.Must(t, err)
	if got.Status != status.Dead {
		t.Fatalf("status = %q, want dead after the earlier conversation guard expires", got.Status)
	}
	if guard := m.poller.statusReports[sess.ID]; guard != (reportOrigin{}) {
		t.Fatalf("guard = %+v, want it cleared", guard)
	}
}

// A revived conversation shows how its last turn ended, and that summary
// stays on screen while the first new turn runs. For a CLI whose turn-end
// line outlives its revive, the hook that began the turn outranks it; any
// other CLI's working hook still yields to a resting pane.
func TestAWorkingHookOutranksTheSummaryAReviveBroughtBack(t *testing.T) {
	m := buildModel(t)
	cfg, err := clis.Default()
	testenv.Must(t, err)
	revived := cfg.CLIs["claude"]
	revived.TurnEndOutlivesRevive = true
	cfg.CLIs["outlives"] = revived
	engine, err := status.NewEngine(cfg)
	testenv.Must(t, err)
	m.poller.engine = engine
	reportThroughHooks(t, m, "outlives")
	reportThroughHooks(t, m, "claude")
	for tool, want := range map[string]string{"outlives": status.Working, "claude": status.Finished} {
		sess := store.Session{ID: "revived-" + tool, Tool: tool, Status: status.Starting, AgentLaunchedAt: time.Now()}
		writeHookStatus(t, m, sess.ID, status.Idle)
		if got := deriveStatus(t, m, sess, resting, true); got != status.Idle {
			t.Fatalf("%s: unchanged revived history = %q, want idle", tool, got)
		}
		writeHookStatus(t, m, sess.ID, status.Working)
		if got := deriveStatus(t, m, sess, resting, true); got != want {
			t.Fatalf("%s: a new turn under the revived summary = %q, want %q", tool, got, want)
		}
	}
}
