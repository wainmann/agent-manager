package sessioncmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

const brokenReviver = `
[clis.broken]
command = "echo launched"
resume_by_id_command = "am-missing-revive-binary {id}"
default_status = "idle"
`

// deadReviver starts a reporter session, gives it conv-old, and kills it so
// its pane is gone.
func deadReviver(t *testing.T, h *sessionHarness) Session {
	t.Helper()
	created, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "reviver", Tool: "reporter"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, "launched")
	testenv.Must(t, h.store.SetAgentSessionID(created.ID, "conv-old"))
	if _, err := h.sessions.Kill(h.caller.ID, created.ID); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	return created
}

func TestReviveResumeOpensTheChosenConversationOnAMissingPane(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	h := newSessionHarness(t)
	created := deadReviver(t, h)

	revived, err := h.sessions.ReviveConversation(h.caller.ID, created.ID, "conv-new")
	if err != nil {
		t.Fatalf("ReviveConversation: %v", err)
	}
	if revived.AgentSessionID != "conv-new" || !revived.Running {
		t.Fatalf("revived = %+v, want conv-new on a running row", revived)
	}
	if got := storedConversation(t, h.store, created.ID); got != "conv-new" {
		t.Fatalf("stored conversation = %q, want conv-new", got)
	}
	stored, err := h.store.Get(created.ID)
	testenv.Must(t, err)
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, fmt.Sprintf("resumed conv-new launch=%d", store.LaunchStamp(stored.AgentLaunchedAt)))

	if _, err := h.sessions.Kill(h.caller.ID, created.ID); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	again, err := h.sessions.Revive(h.caller.ID, created.ID)
	if err != nil {
		t.Fatalf("second Revive: %v", err)
	}
	if again.AgentSessionID != "conv-new" {
		t.Fatalf("second revive = %+v, want conv-new", again)
	}
	stored, err = h.store.Get(created.ID)
	testenv.Must(t, err)
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, fmt.Sprintf("resumed conv-new launch=%d", store.LaunchStamp(stored.AgentLaunchedAt)))
}

func TestReviveResumeOpensTheChosenConversationInsideItsLivePane(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	h := newSessionHarness(t)
	created, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "reviver", Tool: "reporter"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, "launched")
	waitForAgentGone(t, h.driver, created.ID)
	testenv.Must(t, h.store.SetAgentSessionID(created.ID, "conv-old"))

	revived, err := h.sessions.ReviveConversation(h.caller.ID, created.ID, "conv-new")
	if err != nil {
		t.Fatalf("ReviveConversation: %v", err)
	}
	if revived.AgentSessionID != "conv-new" {
		t.Fatalf("revived = %+v, want conv-new", revived)
	}
	stored, err := h.store.Get(created.ID)
	testenv.Must(t, err)
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, fmt.Sprintf("resumed conv-new launch=%d", store.LaunchStamp(stored.AgentLaunchedAt)))
	if !h.driver.Exists(created.ID) {
		t.Fatal("an in-pane revive keeps the pane")
	}

	waitForAgentGone(t, h.driver, created.ID)
	if _, err := h.sessions.Revive(h.caller.ID, created.ID); err != nil {
		t.Fatalf("second Revive: %v", err)
	}
	if got := storedConversation(t, h.store, created.ID); got != "conv-new" {
		t.Fatalf("stored conversation after the second revive = %q, want conv-new", got)
	}
	stored, err = h.store.Get(created.ID)
	testenv.Must(t, err)
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, fmt.Sprintf("resumed conv-new launch=%d", store.LaunchStamp(stored.AgentLaunchedAt)))
}

func saveCodexConversation(t *testing.T, home, cwd, id string) {
	t.Helper()
	rollout := filepath.Join(home, "sessions", "2026", "rollout-"+id+".jsonl")
	testenv.Must(t, os.MkdirAll(filepath.Dir(rollout), 0o755))
	meta, err := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"session_id": id, "cwd": cwd}})
	testenv.Must(t, err)
	testenv.Must(t, os.WriteFile(rollout, append(meta, '\n'), 0o644))
}

func TestReviveResumeRefusesWhatItCannotResume(t *testing.T) {
	h := newSessionHarness(t)
	managerHome := t.TempDir()
	t.Setenv("CODEX_HOME", managerHome)
	testenv.Must(t, os.MkdirAll(filepath.Join(managerHome, "sessions"), 0o755))
	created := deadReviver(t, h)

	saver, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "saver", Tool: "saver"})
	if err != nil {
		t.Fatalf("Create saver: %v", err)
	}
	if _, err := h.sessions.Kill(h.caller.ID, saver.ID); err != nil {
		t.Fatalf("Kill saver: %v", err)
	}
	plain, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "plain", Tool: "echoer"})
	if err != nil {
		t.Fatalf("Create echoer: %v", err)
	}
	if _, err := h.sessions.Kill(h.caller.ID, plain.ID); err != nil {
		t.Fatalf("Kill echoer: %v", err)
	}
	holder, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "holder", Tool: "reporter"})
	if err != nil {
		t.Fatalf("Create holder: %v", err)
	}
	testenv.Must(t, h.store.SetAgentSessionID(holder.ID, "conv-held"))

	for _, tc := range []struct {
		name, target, resume, want string
	}{
		{"invalid id", created.ID, "not an id", "is not a conversation id"},
		{"unsupported tool", plain.ID, "conv-new", "cannot resume a conversation by id"},
		{"missing saved conversation", saver.ID, "conv-unsaved", "has no conversation conv-unsaved saved in"},
		{"conversation another row holds", created.ID, "conv-held", "already session " + holder.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := storedConversation(t, h.store, tc.target)
			_, err := h.sessions.ReviveConversation(h.caller.ID, tc.target, tc.resume)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("revive --resume %q = %v, want %q", tc.resume, err, tc.want)
			}
			if h.driver.Exists(tc.target) {
				t.Fatal("a refused override launched a pane")
			}
			if got := storedConversation(t, h.store, tc.target); got != before {
				t.Fatalf("a refused override moved the row from %q to %q", before, got)
			}
		})
	}

	savedRow, err := h.store.Get(saver.ID)
	testenv.Must(t, err)
	saveCodexConversation(t, managerHome, savedRow.Cwd, "conv-saved")
	if _, err := h.sessions.ReviveConversation(h.caller.ID, saver.ID, "conv-saved"); err != nil {
		t.Fatalf("revive on a conversation saved in the row's directory: %v", err)
	}
	if got := storedConversation(t, h.store, saver.ID); got != "conv-saved" {
		t.Fatalf("saver row = %q, want conv-saved", got)
	}
}

func TestReviveResumeAllowsTheTargetsOwnConversation(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	h := newSessionHarness(t)
	created := deadReviver(t, h)
	revived, err := h.sessions.ReviveConversation(h.caller.ID, created.ID, "conv-old")
	if err != nil {
		t.Fatalf("ReviveConversation on its own id: %v", err)
	}
	if revived.AgentSessionID != "conv-old" {
		t.Fatalf("revived = %+v, want conv-old", revived)
	}
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, "resumed conv-old")
}

func TestReviveResumeKeepsTheStoredConversationWhenTheLaunchFails(t *testing.T) {
	for _, pane := range []string{"missing", "shell"} {
		t.Run(pane, func(t *testing.T) {
			testenv.SkipPOSIXShell(t)
			h := newSessionHarness(t)
			h.sessions.loadConfig = testConfigLoader(t, sessionConfig+brokenReviver)
			created, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "broken", Tool: "broken"})
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, "launched")
			if pane == "missing" {
				if _, err := h.sessions.Kill(h.caller.ID, created.ID); err != nil {
					t.Fatalf("Kill: %v", err)
				}
			} else {
				waitForAgentGone(t, h.driver, created.ID)
			}
			testenv.Must(t, h.store.SetAgentSessionID(created.ID, "conv-old"))
			before, err := h.store.Get(created.ID)
			testenv.Must(t, err)

			if _, err := h.sessions.ReviveConversation(h.caller.ID, created.ID, "conv-new"); err == nil {
				t.Fatal("revive on a missing binary succeeded")
			}
			after, err := h.store.Get(created.ID)
			testenv.Must(t, err)
			if after.AgentSessionID != "conv-old" || !after.AgentLaunchedAt.Equal(before.AgentLaunchedAt) {
				t.Fatalf("failed override left the row at %+v, want conv-old and the old launch", after)
			}
			if pane == "missing" && h.driver.Exists(created.ID) {
				t.Fatal("failed override left a pane")
			}
		})
	}
}

func TestReviveResumeRefusesWhileTheAgentIsStillRunning(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	h := newSessionHarness(t)
	created, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "chatty", Tool: "resting"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, "❯")
	testenv.Must(t, h.store.SetAgentSessionID(created.ID, "conv-old"))

	if _, err := h.sessions.ReviveConversation(h.caller.ID, created.ID, "conv-new"); err == nil ||
		!strings.Contains(err.Error(), "still running") {
		t.Fatalf("override on a running agent = %v, want still running", err)
	}
	if got := storedConversation(t, h.store, created.ID); got != "conv-old" {
		t.Fatalf("refused override moved the row to %q", got)
	}
	stored, err := h.store.Get(created.ID)
	testenv.Must(t, err)
	if stored.Status == status.Dead {
		t.Fatal("refused override stopped the running agent")
	}
}

// An agent closed before its first prompt left no conversation to resume, so
// a revive launches it again under the id its row already holds.
func TestReviveLaunchesAConversationThatWasNeverSaved(t *testing.T) {
	for _, livePane := range []bool{false, true} {
		for _, saved := range []bool{false, true} {
			t.Run(fmt.Sprintf("livePane=%v saved=%v", livePane, saved), func(t *testing.T) {
				claudeDir := t.TempDir()
				t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
				h := newSessionHarness(t)
				created, err := h.sessions.Create(h.caller.ID, CreateSessionOptions{Name: "minted", Tool: "minter"})
				testenv.Must(t, err)
				id := storedConversation(t, h.store, created.ID)
				waitForSessionOutput(t, h.sessions, h.caller.ID, created.ID, id)
				if saved {
					testenv.WriteFile(t, filepath.Join(claudeDir, "projects", "another-folder", id+".jsonl"), "{}\n", time.Now())
				}
				if livePane {
					waitForAgentGone(t, h.driver, created.ID)
				} else if _, err := h.sessions.Kill(h.caller.ID, created.ID); err != nil {
					t.Fatalf("Kill: %v", err)
				}

				revived, err := h.sessions.Revive(h.caller.ID, created.ID)
				testenv.Must(t, err)
				if revived.AgentSessionID != id {
					t.Fatalf("revived on conversation %q, want %q", revived.AgentSessionID, id)
				}
				launches := 1
				if livePane {
					launches = 2
				}
				pane := ""
				for deadline := time.Now().Add(15 * time.Second); strings.Count(pane, id) < launches; time.Sleep(100 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("pane never showed launch %d:\n%s", launches, pane)
					}
					pane, err = h.driver.CapturePane(created.ID)
					testenv.Must(t, err)
				}
				if resumed := strings.Contains(pane, "resumed"); resumed != saved {
					t.Fatalf("resumed = %v, want %v; pane:\n%s", resumed, saved, pane)
				}
			})
		}
	}
}
