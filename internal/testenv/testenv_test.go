package testenv

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsolateGit(t *testing.T) {
	RequireGit(t)
	bound := map[string]string{
		"GIT_DIR":        "/elsewhere/.git",
		"GIT_WORK_TREE":  "/elsewhere",
		"GIT_INDEX_FILE": "/elsewhere/.git/index",
		"GIT_COMMON_DIR": "/elsewhere/.git",
	}
	for key, value := range bound {
		t.Setenv(key, value)
	}
	t.Setenv("GIT_EDITOR", "true")
	if err := IsolateGit(); err != nil {
		t.Fatal(err)
	}
	left := map[string]string{}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_EDITOR"} {
		if value, ok := os.LookupEnv(key); ok {
			left[key] = value
		}
	}
	if want := map[string]string{"GIT_EDITOR": "true"}; !maps.Equal(left, want) {
		t.Fatalf("environment after IsolateGit = %v, want %v", left, want)
	}
}

func TestIsolateGitReportsAFailedGit(t *testing.T) {
	SkipPOSIXShell(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	err := IsolateGit()
	if want := "git rev-parse --local-env-vars: exit status 3"; err == nil || err.Error() != want {
		t.Fatalf("IsolateGit() = %v, want %s", err, want)
	}
}

func TestIsolateGitWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GIT_DIR", "/elsewhere/.git")
	if err := IsolateGit(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GIT_DIR"); got != "/elsewhere/.git" {
		t.Fatalf("GIT_DIR = %q, want it left alone", got)
	}
}

func TestWaitForReportsWhenDoneTurnsTrue(t *testing.T) {
	calls := 0
	if !WaitFor(time.Second, func() bool { calls++; return calls == 3 }) {
		t.Fatal("WaitFor gave up before done reported true")
	}
	if calls != 3 {
		t.Fatalf("done ran %d times, want 3", calls)
	}
}

func TestWaitForGivesUpAfterTheTimeout(t *testing.T) {
	start := time.Now()
	if WaitFor(50*time.Millisecond, func() bool { return false }) {
		t.Fatal("WaitFor reported a condition that never held")
	}
	if waited := time.Since(start); waited < 50*time.Millisecond {
		t.Fatalf("WaitFor gave up after %v, before its timeout", waited)
	}
}

func TestRemoveIfNewKeepsADirectoryThatAlreadyExisted(t *testing.T) {
	existing := t.TempDir()
	created := filepath.Join(t.TempDir(), "created")
	t.Run("register", func(t *testing.T) {
		RemoveIfNew(t, existing)
		RemoveIfNew(t, created)
		Must(t, os.Mkdir(created, 0o700))
	})
	if _, err := os.Stat(existing); err != nil {
		t.Fatalf("a directory that existed before was removed: %v", err)
	}
	if _, err := os.Stat(created); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a directory the test created was left behind: %v", err)
	}
}
