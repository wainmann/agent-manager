//go:build unix

package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/testenv"
)

// standInOpener puts a script on PATH under the name of the platform's URL
// handler.
func standInOpener(t *testing.T, script string) {
	t.Helper()
	onWSL(t, false, "")
	dir := t.TempDir()
	name := webCommand(runtime.GOOS, "").Args[0]
	testenv.Must(t, os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestDefaultOpenerReportsAHandlerThatFails(t *testing.T) {
	standInOpener(t, "exit 3")
	err := DefaultOpener("https://example.com/docs?token=secret")
	if err == nil {
		t.Fatal("DefaultOpener = nil for a handler that exited 3")
	}
	if !strings.Contains(err.Error(), "exit status 3") || strings.Contains(err.Error(), "token=secret") {
		t.Fatalf("DefaultOpener = %q, want the exit status and not the URL", err)
	}
}

func TestDefaultOpenerAcceptsAHandlerThatSucceeds(t *testing.T) {
	standInOpener(t, "exit 0")
	if err := DefaultOpener("https://example.com/docs"); err != nil {
		t.Fatalf("DefaultOpener = %v", err)
	}
}

// xdg-open can stay up for as long as the browser it started.
func TestDefaultOpenerDoesNotWaitForAHandlerThatStaysUp(t *testing.T) {
	standInOpener(t, "exec sleep 30")
	started := time.Now()
	if err := DefaultOpener("https://example.com/docs"); err != nil {
		t.Fatalf("DefaultOpener = %v", err)
	}
	if took := time.Since(started); took > 15*time.Second {
		t.Fatalf("DefaultOpener took %s", took)
	}
}
