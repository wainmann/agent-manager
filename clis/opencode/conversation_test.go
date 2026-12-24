package opencode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/agentsession"
	"github.com/YoanWai/agent-manager/internal/clitest"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// stubList substitutes the `session list --format json` output capture,
// snapshot and recapture read.
func stubList(t *testing.T, entries []listEntry) {
	t.Helper()
	saved := sessionList
	sessionList = func(string, agentsession.Env) ([]listEntry, error) { return entries, nil }
	t.Cleanup(func() { sessionList = saved })
}

func TestCaptureOpencodePicksSessionAfterLaunchInCwd(t *testing.T) {
	launch := time.Now()
	stubList(t, []listEntry{
		// Ours: same cwd, created just after launch.
		{ID: "ses_ours", Directory: "/repo", Created: launch.Add(2 * time.Second).UnixMilli()},
		// A conversation in a different cwd started after launch: not ours.
		{ID: "ses_other", Directory: "/elsewhere", Created: launch.Add(time.Second).UnixMilli()},
		// An older conversation in the same cwd predates the launch: not ours.
		{ID: "ses_old", Directory: "/repo", Created: launch.Add(-time.Hour).UnixMilli()},
	})

	id, ok := capture("/repo", launch, map[string]bool{})
	if !ok || id != "ses_ours" {
		t.Fatalf("got id=%q ok=%v, want ses_ours true", id, ok)
	}
}

func TestCaptureOpencodeSkipsClaimed(t *testing.T) {
	launch := time.Now()
	stubList(t, []listEntry{
		{ID: "ses_2", Directory: "/repo", Created: launch.Add(2 * time.Second).UnixMilli()},
		{ID: "ses_1", Directory: "/repo", Created: launch.Add(time.Second).UnixMilli()},
	})

	// ses_1 already belongs to another session, so the earliest unclaimed
	// match wins instead.
	id, ok := capture("/repo", launch, map[string]bool{"ses_1": true})
	if !ok || id != "ses_2" {
		t.Fatalf("got id=%q ok=%v, want ses_2 true", id, ok)
	}
}

// The id goes on to a command line, so a row whose id is shaped like
// anything else is never captured.
func TestCaptureOpencodeSkipsAMalformedID(t *testing.T) {
	launch := time.Now()
	stubList(t, []listEntry{
		{ID: "ses_x; rm -rf ~", Directory: "/repo", Created: launch.Add(time.Second).UnixMilli()},
	})
	if id, ok := capture("/repo", launch, map[string]bool{}); ok {
		t.Fatalf("captured %q from a malformed id", id)
	}
}

// A row as OpenCode 2.0.32 prints it, the shape 1.x prints too; 2.x moved
// `export` under `session` and its directory under info.location, so the
// list is the one read that both majors answer alike.
func TestOpencodeListEntryDecodesTheCLIRow(t *testing.T) {
	row := `[{"id":"ses_eb8192175ffea6gsra76daLse9","title":"Greeting","updated":1792207675880,` +
		`"created":1792207675035,"projectId":"8a5b962fcf81bd76d3cda282b2b948a94f4c15be","directory":"/tmp/ocproj"}]`
	var entries []listEntry
	testenv.Must(t, json.Unmarshal([]byte(row), &entries))
	want := listEntry{ID: "ses_eb8192175ffea6gsra76daLse9", Directory: "/tmp/ocproj", Created: 1792207675035, Updated: 1792207675880}
	if len(entries) != 1 || entries[0] != want {
		t.Fatalf("decoded %+v, want %+v", entries, want)
	}
}

func TestSnapshotOpencodeRecordsTheListUpdateTimes(t *testing.T) {
	store := clitest.Load(t, CLI).Conversations
	stubList(t, []listEntry{
		{ID: "ses_ours", Directory: "/repo", Updated: 3000},
		{ID: "ses_other", Directory: "/elsewhere", Updated: 2000},
	})
	snapshot, err := store.Snapshot(agentsession.ManagerEnv, "/repo", "")
	testenv.Must(t, err)
	if len(snapshot) != 1 || snapshot["ses_ours"] != 3000*int64(time.Millisecond) {
		t.Fatalf("got %v, want only ses_ours at %d", snapshot, 3000*int64(time.Millisecond))
	}
}

func TestRecaptureOpencodeBindsOnlyWhatOutranTheSnapshot(t *testing.T) {
	store := clitest.Load(t, CLI).Conversations
	stubList(t, []listEntry{
		{ID: "ses_ours", Directory: "/repo", Updated: 1000},
		{ID: "ses_other", Directory: "/elsewhere", Updated: 2000},
	})
	snapshot, err := store.Snapshot(agentsession.ManagerEnv, "/repo", "")
	testenv.Must(t, err)
	if id, ok := agentsession.Recapture(store, "/repo", snapshot, map[string]bool{}); ok {
		t.Fatalf("a conversation that merely predates the relaunch must not bind, got %q", id)
	}
	// Picking the conversation reopens it: info.time.updated advances.
	stubList(t, []listEntry{
		{ID: "ses_ours", Directory: "/repo", Updated: 3000},
		{ID: "ses_other", Directory: "/elsewhere", Updated: 2000},
	})
	id, ok := agentsession.Recapture(store, "/repo", snapshot, map[string]bool{})
	if !ok || id != "ses_ours" {
		t.Fatalf("got id=%q ok=%v, want ses_ours true", id, ok)
	}
}

func TestRecaptureOpencodeRefusesTwoThatOutranTheSnapshot(t *testing.T) {
	store := clitest.Load(t, CLI).Conversations
	stubList(t, []listEntry{
		{ID: "ses_1", Directory: "/repo", Updated: 1000},
		{ID: "ses_2", Directory: "/repo", Updated: 1000},
	})
	snapshot, err := store.Snapshot(agentsession.ManagerEnv, "/repo", "")
	testenv.Must(t, err)
	stubList(t, []listEntry{
		{ID: "ses_1", Directory: "/repo", Updated: 3000},
		{ID: "ses_2", Directory: "/repo", Updated: 4000},
	})
	if id, ok := agentsession.Recapture(store, "/repo", snapshot, map[string]bool{}); ok {
		t.Fatalf("expected no match for two resumed conversations, got %q", id)
	}
}

func TestSavedOpencodeSessionList(t *testing.T) {
	cli := clitest.Load(t, CLI)
	testenv.SkipPOSIXShell(t)
	cwd := agentsession.ResolvePath(t.TempDir())
	for _, tc := range []struct {
		name, stdout, stderr string
		exit                 int
		wantSaved            bool
		wantError            []string
		omit                 []string
	}{
		{
			name: "missing proxy", exit: 2,
			stderr:    "missing proxy environment\n  HTTPS_PROXY is required\n",
			wantError: []string{"exit status 2", "missing proxy environment HTTPS_PROXY is required"},
		},
		{
			name: "redacted stderr", exit: 2,
			stderr:    "missing proxy token=token-secret password: password-secret https://user:pass@host/",
			wantError: []string{"exit status 2", "missing proxy", "[REDACTED]"},
			omit:      []string{"token-secret", "password-secret", "user:pass"},
		},
		{
			name: "stderr tail", exit: 2,
			stderr:    "START-OF-OUTPUT" + strings.Repeat("noise ", 200) + "END-OF-OUTPUT\n",
			wantError: []string{"exit status 2", "END-OF-OUTPUT"}, omit: []string{"START-OF-OUTPUT"},
		},
		{
			name: "stdout fallback", exit: 2, stdout: "missing proxy on stdout",
			wantError: []string{"exit status 2", "missing proxy on stdout"},
		},
		{
			name:      "invalid JSON",
			stdout:    "START-OF-OUTPUT" + strings.Repeat("noise ", 200) + "token=json-secret END-OF-OUTPUT",
			wantError: []string{"invalid character", "END-OF-OUTPUT", "[REDACTED]"},
			omit:      []string{"START-OF-OUTPUT", "json-secret"},
		},
		{
			name: "saved with stderr warning", stderr: "warning from wrapper",
			stdout: `[{"id":"ses_saved","directory":` + testenv.JSONString(cwd) + `,"updated":123}]`, wantSaved: true,
		},
		{name: "missing id", stdout: `[{"id":"ses_other","directory":` + testenv.JSONString(cwd) + `}]`},
		{name: "other directory", stdout: `[{"id":"ses_saved","directory":` + testenv.JSONString(t.TempDir()) + `}]`},
		{name: "empty list", stdout: `[]`},
		{name: "null list", stdout: `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
			script := fmt.Sprintf("#!/bin/sh\n[ \"$*\" = 'session list --format json --standalone' ] || exit 99\nprintf '%%s\\n' %s\nprintf '%%s\\n' %s >&2\nexit %d\n", quote(tc.stdout), quote(tc.stderr), tc.exit)
			path := filepath.Join(bin, "opencode")
			testenv.Must(t, os.WriteFile(path, []byte(script), 0o755))
			saved, err := cli.HasSaved("opencode", "ses_saved", agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"PATH": bin}})
			if len(tc.wantError) == 0 {
				if saved != tc.wantSaved || err != nil {
					t.Fatalf("Saved = %v, %v, want %v, nil", saved, err, tc.wantSaved)
				}
				return
			}
			if saved || err == nil {
				t.Fatalf("Saved = %v, %v, want false and an error", saved, err)
			}
			t.Log(err)
			if !strings.HasPrefix(err.Error(), "cannot read the conversations opencode saved:") {
				t.Errorf("error lost its prefix: %v", err)
			}
			for _, want := range tc.wantError {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			for _, secret := range tc.omit {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error contains %q", secret)
				}
			}
		})
	}
}

// fakeFork puts an opencode on PATH whose api call answers with the
// given body.
func fakeFork(t *testing.T, body string) {
	t.Helper()
	testenv.FakeCLI(t, "opencode", "test \"$1\" = api || exit 2\nprintf '%s\\n' '"+body+"'\n")
}

func TestForkOpensTheCopyOpencodeNames(t *testing.T) {
	fakeFork(t, `{"data":{"id":"ses_copy1"}}`)
	id, err := fork(t.TempDir(), "ses_source")
	if err != nil || id != "ses_copy1" {
		t.Fatalf("Fork = %q, %v; want ses_copy1", id, err)
	}
}

func TestForkRefusesAnAnswerThatNamesNoSession(t *testing.T) {
	for _, body := range []string{`{"data":{"id":"ses_x; rm -rf /"}}`, `{"data":{}}`, `<!doctype html>`} {
		fakeFork(t, body)
		if id, err := fork(t.TempDir(), "ses_source"); err == nil || !strings.Contains(err.Error(), "ses_source") {
			t.Fatalf("Fork on %q = %q, %v; want a refusal naming the source", body, id, err)
		}
	}
}
