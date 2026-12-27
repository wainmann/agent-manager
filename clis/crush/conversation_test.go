package crush

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/agentsession"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

// A revive with an id Crush was given asks Crush whether it holds that
// conversation. The answer is read past a wrapper's warning, a missing
// conversation is no error, and a failure names the command without the
// secrets the output carried.
func TestSavedAsksCrushForTheConversation(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	cwd := agentsession.ResolvePath(t.TempDir())
	const id = "49b59614-8228-4eeb-a62c-ea3a752ef61f"
	for _, tc := range []struct {
		name, stdout, stderr string
		exit                 int
		wantSaved            bool
		wantError            []string
		omit                 []string
	}{
		{
			name: "saved with warning", exit: 0, stderr: "warning from wrapper",
			stdout:    `{"meta":{"id":"e14bb1a9ae08ef12","uuid":"` + id + `","title":"test"}}`,
			wantSaved: true,
		},
		{
			name: "missing conversation", exit: 1,
			stdout: "session not found: " + id,
		},
		{
			name: "read failure", exit: 2,
			stderr:    "missing proxy token=token-secret password: password-secret https://user:pass@host/",
			wantError: []string{"crush session show", "exit status 2", "missing proxy", "[REDACTED]"},
			omit:      []string{"token-secret", "password-secret", "user:pass"},
		},
		{
			name:      "invalid JSON",
			stdout:    "START-OF-OUTPUT" + strings.Repeat("noise ", 200) + "token=json-secret END-OF-OUTPUT",
			wantError: []string{"crush session show", "END-OF-OUTPUT", "[REDACTED]"},
			omit:      []string{"START-OF-OUTPUT", "json-secret"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
			script := fmt.Sprintf("#!/bin/sh\n[ \"$*\" = 'session show %s --json' ] || exit 99\n[ \"$CRUSH_CLIENT_SERVER\" = 0 ] || exit 98\nprintf '%%s\\n' %s\nprintf '%%s\\n' %s >&2\nexit %d\n", id, quote(tc.stdout), quote(tc.stderr), tc.exit)
			if err := os.WriteFile(filepath.Join(bin, "crush"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			saved, err := saved(id, agentsession.Launch{Cwd: cwd, Env: agentsession.Env{"PATH": bin}})
			if len(tc.wantError) == 0 {
				if saved != tc.wantSaved || err != nil {
					t.Fatalf("saved = %v, %v, want %v, nil", saved, err, tc.wantSaved)
				}
				return
			}
			if saved || err == nil {
				t.Fatalf("saved = %v, %v, want false and an error", saved, err)
			}
			if !strings.HasPrefix(err.Error(), "crush session show: ") {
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
