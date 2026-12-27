package execution

import (
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/clitest"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
)

// crushFrame is a pane captured from Crush, read from its folder.
func crushFrame(t *testing.T, name string) string {
	t.Helper()
	return clitest.Pane(t, "../../../../clis/crush/testdata/panes/1.1.0/"+name+".txt")
}

// crushReports makes the poller read Crush's hook status, as a launch wires it.
func crushReports(t *testing.T, m *harness) {
	t.Helper()
	m.poller.clis["crush"] = builtinCLIs(t)["crush"]
}

// An interrupt fires no hook, so a turn the user cut short leaves the
// status at working until the pane shows the interrupt: the row then reads
// idle, on a first launch and on a revive alike.
func TestCrushInterruptReturnsIdle(t *testing.T) {
	for _, tc := range []struct {
		name, frame string
		launchedAt  time.Time
	}{
		{"initial", "startup", time.Time{}},
		{"revived", "finished", time.Now()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := buildModel(t)
			defaultEngine(t, m)
			crushReports(t, m)
			pane := crushFrame(t, tc.frame)
			sess := store.Session{ID: "crush-interrupt", Tool: "crush", Status: status.Starting, AgentLaunchedAt: tc.launchedAt}
			writeHookStatus(t, m, sess.ID, status.Working)
			if got := deriveStatus(t, m, sess, pane, true); got != status.Working {
				t.Fatalf("before interrupt = %q want working", got)
			}
			writeHookStatus(t, m, sess.ID, status.Idle)
			if got := deriveStatus(t, m, sess, pane, true); got != status.Idle {
				t.Fatalf("after interrupt = %q want idle", got)
			}
		})
	}
}

// SessionStart reports idle without knowing what the conversation holds,
// so a dialog open on screen wins over it.
func TestCrushIdleReportYieldsToAnOpenDialog(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	crushReports(t, m)
	sess := store.Session{ID: "crush-dialog", Tool: "crush", Status: status.Idle, AgentLaunchedAt: time.Now()}
	writeHookStatus(t, m, sess.ID, status.Idle)
	if got := deriveStatus(t, m, sess, crushFrame(t, "model-picker"), true); got != status.Waiting {
		t.Fatalf("open model picker = %q want waiting", got)
	}
}

// A revived conversation shows how its last turn ended. That summary must
// not outrank the hook that began a new turn, and the hook that ended it
// settles the row again.
func TestCrushStatusHooksDistinguishRevivedHistoryFromNewTurn(t *testing.T) {
	m := buildModel(t)
	defaultEngine(t, m)
	crushReports(t, m)
	pane := crushFrame(t, "finished")
	sess := store.Session{ID: "crush-revived", Tool: "crush", Status: status.Starting, AgentLaunchedAt: time.Now()}

	writeHookStatus(t, m, sess.ID, status.Idle)
	if got := deriveStatus(t, m, sess, pane, true); got != status.Idle {
		t.Fatalf("unchanged revived history = %q want idle", got)
	}
	writeHookStatus(t, m, sess.ID, status.Working)
	if got := deriveStatus(t, m, sess, pane, true); got != status.Working {
		t.Fatalf("new turn = %q want working", got)
	}
	writeHookStatus(t, m, sess.ID, status.Finished)
	if got := deriveStatus(t, m, sess, pane, true); got != status.Finished {
		t.Fatalf("completed turn = %q want finished", got)
	}
}
