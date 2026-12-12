//go:build !windows

package conversation

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/tmux"

	"github.com/YoanWai/agent-manager/internal/testenv"
)

// The record names the process the launch line execs into, which is the
// agent.
func TestRecordCommandNamesTheProcessItExecsInto(t *testing.T) {
	path := filepath.Join(t.TempDir(), "row.agent")
	pidFile := filepath.Join(t.TempDir(), "pid")
	line := RecordCommand(path, 1700000000123) + "; exec sh -c 'echo $$ > " + pidFile + "'"
	if out, err := exec.Command("sh", "-c", line).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", line, err, out)
	}
	agent, found, err := ReadAgent(path)
	if err != nil || !found {
		t.Fatalf("ReadAgent = %+v %v %v", agent, found, err)
	}
	pid, err := os.ReadFile(pidFile)
	testenv.Must(t, err)
	if strconv.Itoa(agent.PID)+"\n" != string(pid) || agent.Launch != 1700000000123 || agent.TTY == "" {
		t.Fatalf("record = %+v, want pid %s and launch 1700000000123", agent, pid)
	}
}

// The shell that ran the launch line marks the record once the agent has
// quit.
func TestReadAgentSeesTheEndedMark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "row.agent")
	line := RecordCommand(path, 7) + "; exec true"
	if out, err := exec.Command("sh", "-c", "sh -c "+tmux.ShellQuote(line)+"; "+EndedCommand(path)).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	agent, found, err := ReadAgent(path)
	if err != nil || !found || !agent.Ended || agent.Launch != 7 {
		t.Fatalf("ReadAgent = %+v %v %v, want launch 7 ended", agent, found, err)
	}
	if running, err := agent.Running(); err != nil || running {
		t.Fatalf("an ended agent runs = %v, %v", running, err)
	}
}

// When an exited agent's PID is recycled to another user's process (such as a
// system daemon or another Android app UID), kill(pid, 0) returns EPERM. That
// process cannot be the launched agent, so Alive and Running must report false
// without failing on an unreadable /proc/<pid>/stat or proc_pidinfo.
func TestRunningTreatsAnotherUsersRecycledPIDAsNotRunning(t *testing.T) {
	if err := syscall.Kill(1, 0); !errors.Is(err, syscall.EPERM) {
		t.Skipf("PID 1 signal precondition not met (kill(1, 0) = %v, want EPERM)", err)
	}
	if Alive(1) {
		t.Fatal("Alive(1) = true for another user's process, want false")
	}
	agent := Agent{PID: 1, Launch: 7, Recorded: time.Now()}
	if running, err := agent.Running(); err != nil || running {
		t.Fatalf("Running() for another user's PID = %v, %v; want false, nil", running, err)
	}
	if id, err := heldConversation(agent, antigravityConversation); err != nil || id != "" {
		t.Fatalf("heldConversation() for another user's PID = %q, %v; want empty, nil", id, err)
	}
}
