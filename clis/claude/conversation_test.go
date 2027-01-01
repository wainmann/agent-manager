package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/agentsession"
	"github.com/YoanWai/agent-manager/internal/clitest"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestClaudeProjectSlug(t *testing.T) {
	if got := projectSlug("/private/tmp/am_work.dir"); got != "-private-tmp-am-work-dir" {
		t.Fatalf("slug = %q", got)
	}
}

// The tail reader returns the newest kept user text and the newest
// assistant text block, stepping over tool results, sidechains and meta
// entries.
func TestClaudeTranscriptTail(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	cwd := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", projectSlug(agentsession.ResolvePath(cwd)))
	testenv.Must(t, os.MkdirAll(dir, 0o755))
	lines := []string{
		`{"type":"user","message":{"role":"user","content":"first prompt"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"First reply."}]}}`,
		`{"type":"user","message":{"role":"user","content":"manager directive to skip"}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ignored"}]}}`,
		`{"type":"user","isSidechain":true,"message":{"role":"user","content":"sidechain prompt"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Second reply.\nIt spans lines."}]}}`,
	}
	path := filepath.Join(dir, "abc.jsonl")
	testenv.Must(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644))
	keep := func(text string) string {
		if strings.HasPrefix(text, "manager directive") {
			return ""
		}
		return text
	}
	prompt, reply, ok := transcriptTail(path, keep)
	if !ok {
		t.Fatal("transcript should be readable")
	}
	if prompt != "first prompt" {
		t.Fatalf("prompt = %q, want the newest kept user text", prompt)
	}
	if reply != "Second reply.\nIt spans lines." {
		t.Fatalf("reply = %q, want the newest text block", reply)
	}
	if _, _, ok := transcriptTail(filepath.Join(dir, "missing.jsonl"), keep); ok {
		t.Fatal("missing transcript should not read ok")
	}
}

func TestClaudeTranscriptPath(t *testing.T) {
	if _, err := clitest.Load(t, CLI).Transcript.Path(agentsession.Launch{Cwd: t.TempDir()}, "abc"); err != nil {
		t.Fatalf("claude path: %v", err)
	}
}

func TestSavedFindsAConversationOnlyWhereTheToolKeepsIt(t *testing.T) {
	cwd, claudeDir := agentsession.ResolvePath(t.TempDir()), t.TempDir()
	testenv.WriteFile(t, filepath.Join(claudeDir, "projects", projectSlug(cwd), "conv-claude.jsonl"), "{}\n", time.Now())
	clitest.WantSavedOnlyThere(t, CLI, "claude", "conv-claude", agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"CLAUDE_CONFIG_DIR": claudeDir}})
}

func TestSavedReadsTheHomeAndProfileTheLaunchSelects(t *testing.T) {
	cwd, launchHome := agentsession.ResolvePath(t.TempDir()), t.TempDir()
	testenv.WriteFile(t, filepath.Join(launchHome, ".claude", "projects", projectSlug(cwd), "conv-claude.jsonl"), "{}\n", time.Now())
	launch := agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"HOME": launchHome, "USERPROFILE": launchHome}}
	if saved, err := clitest.Load(t, CLI).HasSaved("claude", "conv-claude", launch); err != nil || !saved {
		t.Errorf("conv-claude under %+v = %v %v, want saved", launch, saved, err)
	}
}

func TestUnsavedLooksUnderEveryProject(t *testing.T) {
	claudeDir := t.TempDir()
	launch := agentsession.Launch{Cwd: t.TempDir(), Env: agentsession.Env{"CLAUDE_CONFIG_DIR": claudeDir}}
	cli := clitest.Load(t, CLI)
	if unsaved, err := cli.Unsaved("conv-claude", launch); err != nil || !unsaved {
		t.Errorf("before any conversation = %v %v, want unsaved", unsaved, err)
	}
	testenv.WriteFile(t, filepath.Join(claudeDir, "projects", "another-folder", "conv-claude.jsonl"), "{}\n", time.Now())
	testenv.WriteFile(t, filepath.Join(claudeDir, "projects", "stray-file"), "", time.Now())
	if unsaved, err := cli.Unsaved("conv-claude", launch); err != nil || unsaved {
		t.Errorf("saved under another folder = %v %v, want saved", unsaved, err)
	}
	if unsaved, err := cli.Unsaved("conv-missing", launch); err != nil || !unsaved {
		t.Errorf("an id no project holds = %v %v, want unsaved", unsaved, err)
	}
}

// The project named first cannot be read, and the conversation is in a later one.
func TestUnsavedSearchesPastAProjectItCannotRead(t *testing.T) {
	claudeDir := t.TempDir()
	launch := agentsession.Launch{Cwd: t.TempDir(), Env: agentsession.Env{"CLAUDE_CONFIG_DIR": claudeDir}}
	projects := filepath.Join(claudeDir, "projects")
	testenv.WriteFile(t, filepath.Join(projects, "z-good", "conv-claude.jsonl"), "{}\n", time.Now())
	file := filepath.Join(claudeDir, "a-file")
	testenv.WriteFile(t, file, "", time.Now())
	if err := os.Symlink(file, filepath.Join(projects, "a-bad")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cli := clitest.Load(t, CLI)
	if unsaved, err := cli.Unsaved("conv-claude", launch); err != nil || unsaved {
		t.Errorf("saved past an unreadable project = %v %v, want saved", unsaved, err)
	}
	if unsaved, err := cli.Unsaved("conv-missing", launch); err == nil || unsaved {
		t.Errorf("not found, with a project unread = %v %v, want the error", unsaved, err)
	}
}

// Claude reads a relative CLAUDE_CONFIG_DIR from the directory it starts in,
// which is not the manager's own.
func TestARelativeConfigDirIsReadFromTheSessionsDirectory(t *testing.T) {
	cwd := agentsession.ResolvePath(t.TempDir())
	testenv.WriteFile(t, filepath.Join(cwd, "conf", "projects", projectSlug(cwd), "conv-claude.jsonl"), "{}\n", time.Now())
	launch := agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"CLAUDE_CONFIG_DIR": "conf"}}
	if unsaved, err := clitest.Load(t, CLI).Unsaved("conv-claude", launch); err != nil || unsaved {
		t.Errorf("Unsaved = %v %v, want saved", unsaved, err)
	}
	if saved, err := saved("conv-claude", launch); err != nil || !saved {
		t.Errorf("saved = %v %v, want saved", saved, err)
	}
}
