package pi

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

func TestPiTranscriptPathAndTail(t *testing.T) {
	sessionDir, cwd := t.TempDir(), t.TempDir()
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", sessionDir)
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	clitest.WantTranscript(t, CLI, cwd, "019a1b2c-3d4e-7f60-8a9b-0c1d2e3f4a5b", filepath.Join(sessionDir, cwdKey(cwd)))
}

// omp files the steering it injects as user messages attributed to the
// agent, and marks synthetic ones; neither is a prompt anyone typed.
func TestPiTranscriptTailSkipsAgentAuthoredUserMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"typed prompt"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"the reply"}]}}`,
		`{"type":"message","message":{"role":"user","attribution":"agent","content":[{"type":"text","text":"steering"}]}}`,
		`{"type":"message","message":{"role":"user","synthetic":true,"content":[{"type":"text","text":"synthetic"}]}}`,
		`{"type":"custom","customType":"x","data":{}}`,
	}
	testenv.Must(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644))
	prompt, reply, ok := TranscriptTail(path, func(text string) string { return text })
	if !ok || prompt != "typed prompt" || reply != "the reply" {
		t.Fatalf("tail = %q / %q ok=%v", prompt, reply, ok)
	}
	if _, _, ok := TranscriptTail(filepath.Join(t.TempDir(), "missing.jsonl"), func(text string) string { return text }); ok {
		t.Fatal("a missing file should not read ok")
	}
}

func TestSavedFindsAConversationOnlyWhereTheToolKeepsIt(t *testing.T) {
	cwd, piDir := agentsession.ResolvePath(t.TempDir()), t.TempDir()
	testenv.WriteFile(t, filepath.Join(piDir, "sessions", cwdKey(cwd), "2026-10-29T00-00-00_conv-pi.jsonl"), "{}\n", time.Now())
	clitest.WantSavedOnlyThere(t, CLI, "pi", "conv-pi", agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"PI_CODING_AGENT_DIR": piDir}})
}
