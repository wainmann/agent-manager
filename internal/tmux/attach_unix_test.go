//go:build !windows

package tmux

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func attachOuterClient(t *testing.T, driver *Driver, targetSession string, width, height int) {
	t.Helper()
	outer := testSocket + "attach"
	run := func(args ...string) *exec.Cmd {
		return exec.Command(Binary, append([]string{"-f", "/dev/null"}, SocketArgs(outer, args...)...)...)
	}
	t.Cleanup(func() { run("kill-server").Run() })
	attach := ShellQuote(driver.bin) + " -L " + testSocket + " attach-session -t " + targetSession
	if out, err := run("set-option", "-g", "status", "off", ";",
		"new-session", "-d", "-s", "term", "-x", fmt.Sprint(width), "-y", fmt.Sprint(height), "env -u TMUX "+attach+"; sleep 300").CombinedOutput(); err != nil {
		t.Fatalf("outer terminal: %v: %s", err, out)
	}
	waitFor(t, "an interactive client to attach to "+targetSession, func() bool {
		out, err := tmuxCmd("list-clients", "-t", targetSession, "-F", "#{client_control_mode}").Output()
		if err != nil {
			return false
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.TrimSpace(line) == "0" {
				return true
			}
		}
		return false
	})
}

func windowDimensions(t *testing.T, target string) (int, int) {
	t.Helper()
	out, err := tmuxCmd("display-message", "-p", "-t", target, "#{window_width} #{window_height}").CombinedOutput()
	if err != nil {
		t.Fatalf("display-message: %v: %s", err, out)
	}
	var width, height int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d %d", &width, &height); err != nil {
		t.Fatalf("parse window dimensions %q: %v", out, err)
	}
	return width, height
}

// Issue 849: an interactive client attaching to a managed session whose window
// Resize pinned to manual (including while a control-mode focus watcher is
// attached) must get automatic sizing at its own terminal size, and a later
// host Resize must not re-pin the window while that interactive client is still
// attached.
func TestInteractiveAttachRestoresWindowSizeWhileControlClientIsAttached(t *testing.T) {
	driver := requireTmux(t)
	id := "sshsize" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if err := driver.Create(id, paneDir(), "cat", nil, 100, 30); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })
	if err := driver.Resize(id, 80, 24); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if got := windowSizeOption(t, id); got != "manual" {
		t.Fatalf("after Resize, window-size = %q, want manual", got)
	}

	control, err := driver.OpenControl(id)
	if err != nil {
		t.Fatalf("OpenControl: %v", err)
	}
	t.Cleanup(func() { _ = control.Close() })
	if got := windowSizeOption(t, id); got != "manual" {
		t.Fatalf("control attach flipped window-size to %q, want manual", got)
	}
	// Host Resize still pins when only a control client is attached, and Panes
	// reports Attached as false.
	panes, err := driver.Panes()
	if err != nil {
		t.Fatalf("Panes with control client: %v", err)
	}
	if panes[id].Attached {
		t.Fatal("control-only session reported Attached = true, want false")
	}
	if panes[id].AutoSized {
		t.Fatal("manual-pinned session reported AutoSized = true, want false")
	}
	if err := driver.Resize(id, 90, 26); err != nil {
		t.Fatalf("Resize with control client: %v", err)
	}
	if width, height := windowDimensions(t, windowTarget(id)); width != 90 || height != 26 {
		t.Fatalf("window after control-only Resize = %dx%d, want 90x26", width, height)
	}

	// Attach a real interactive client without PrepareAttach, matching an
	// unmodified remote SSH attach or plain tmux attach.
	attachOuterClient(t, driver, sessionName(id), 140, 40)
	waitFor(t, "window-size to switch to latest and fit the client", func() bool {
		width, height := windowDimensions(t, windowTarget(id))
		return windowSizeOption(t, id) == "latest" && width == 140 && height == 39
	})
	panes, err = driver.Panes()
	if err != nil {
		t.Fatalf("Panes with interactive client: %v", err)
	}
	if !panes[id].Attached {
		t.Fatal("interactive attached session reported Attached = false, want true")
	}
	if !panes[id].AutoSized {
		t.Fatal("interactive attached session reported AutoSized = false, want true")
	}

	// A host Resize while the interactive client is attached must leave it
	// alone and report ErrClientAttached so callers do not cache the skipped
	// box as applied.
	if err := driver.Resize(id, 80, 24); !errors.Is(err, ErrClientAttached) {
		t.Fatalf("Resize while interactive client attached = %v, want ErrClientAttached", err)
	}
	if got := windowSizeOption(t, id); got != "latest" {
		t.Fatalf("after Resize with interactive client, window-size = %q, want latest", got)
	}
	if width, height := windowDimensions(t, windowTarget(id)); width != 140 || height != 39 {
		t.Fatalf("window after Resize with interactive client = %dx%d, want 140x39", width, height)
	}
}

// The client-attached hook must scope itself to managed sessions so another
// session on the same server keeps whatever manual window-size the user set.
func TestAttachSizeHookLeavesUnmanagedSessionsAlone(t *testing.T) {
	driver := requireTmux(t)
	if err := driver.EnsureBindings(); err != nil {
		t.Fatalf("EnsureBindings: %v", err)
	}
	name := "other" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if out, err := tmuxCmd("new-session", "-d", "-s", name, "-x", "100", "-y", "30", "cat").CombinedOutput(); err != nil {
		t.Fatalf("new-session: %v: %s", err, out)
	}
	t.Cleanup(func() { tmuxCmd("kill-session", "-t", name).Run() })
	if out, err := tmuxCmd("resize-window", "-t", name, "-x", "80", "-y", "24").CombinedOutput(); err != nil {
		t.Fatalf("resize-window: %v: %s", err, out)
	}

	attachOuterClient(t, driver, name, 140, 40)
	out, err := tmuxCmd("show-window-options", "-v", "-t", name, "window-size").CombinedOutput()
	if err != nil {
		t.Fatalf("show-window-options: %v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "manual" {
		t.Fatalf("unmanaged session window-size = %q, want manual", got)
	}
}

// EnsureBindings must install its hooks at a stable index so a user's own
// client-attached hook stays intact across repeated setup calls without adding
// duplicate entries.
func TestEnsureBindingsPreservesUserAttachHook(t *testing.T) {
	driver := requireTmux(t)
	if out, err := tmuxCmd("set-hook", "-g", "client-attached[0]", "set-option -g @am_user_hook_test 1").CombinedOutput(); err != nil {
		t.Fatalf("set-hook: %v: %s", err, out)
	}
	t.Cleanup(func() {
		tmuxCmd("set-hook", "-gu", "client-attached[0]").Run()
		tmuxCmd("set-option", "-gu", "@am_user_hook_test").Run()
	})
	for range 2 {
		if err := driver.EnsureBindings(); err != nil {
			t.Fatalf("EnsureBindings: %v", err)
		}
	}
	out, err := tmuxCmd("show-hooks", "-g", "client-attached").CombinedOutput()
	if err != nil {
		t.Fatalf("show-hooks: %v: %s", err, out)
	}
	hooks := string(out)
	if !strings.Contains(hooks, "@am_user_hook_test") {
		t.Fatalf("user client-attached hook was cleared:\n%s", hooks)
	}
	if count := strings.Count(hooks, "client-attached[99]"); count != 1 {
		t.Fatalf("got %d manager client-attached entries, want 1:\n%s", count, hooks)
	}
}

// Switching an already-attached interactive client into another managed
// session fires client-session-changed rather than client-attached; the hook
// must still restore automatic sizing at the client's terminal dimensions even
// when a newer control-mode client is already attached to the target session.
func TestSwitchClientRestoresWindowSize(t *testing.T) {
	driver := requireTmux(t)
	suffix := strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	first, second := "sw1"+suffix, "sw2"+suffix
	for _, id := range []string{first, second} {
		if err := driver.Create(id, paneDir(), "cat", nil, 100, 30); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
		t.Cleanup(func() { driver.Kill(id) })
	}
	if err := driver.Resize(second, 80, 24); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if got := windowSizeOption(t, second); got != "manual" {
		t.Fatalf("after Resize, window-size = %q, want manual", got)
	}

	attachOuterClient(t, driver, sessionName(first), 140, 40)
	clientOut, err := tmuxCmd("list-clients", "-t", sessionName(first), "-F", "#{client_name}").CombinedOutput()
	if err != nil {
		t.Fatalf("list-clients: %v: %s", err, clientOut)
	}
	clientName := strings.TrimSpace(string(clientOut))
	if clientName == "" {
		t.Fatal("interactive client name was empty")
	}

	// Open the control client after the interactive client so it is the more
	// recently active client on the server.
	control, err := driver.OpenControl(second)
	if err != nil {
		t.Fatalf("OpenControl: %v", err)
	}
	t.Cleanup(func() { _ = control.Close() })

	if out, err := tmuxCmd("switch-client", "-c", clientName, "-t", sessionName(second)).CombinedOutput(); err != nil {
		t.Fatalf("switch-client: %v: %s", err, out)
	}
	waitFor(t, "switched session window-size to become latest and fit the client", func() bool {
		width, height := windowDimensions(t, windowTarget(second))
		return windowSizeOption(t, second) == "latest" && width == 140 && height == 39
	})
}

// If an interactive client attaches between Resize's pre-check and
// resize-window, resizeWindow observes the non-zero attached count right after
// resize-window, restores automatic sizing, and reports ErrClientAttached.
func TestResizeRestoresAutoSizeWhenInteractiveClientAttachesMidResize(t *testing.T) {
	dir := t.TempDir()
	callLog := filepath.Join(dir, "calls")
	stub := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + ShellQuote(callLog) + "\n" +
		"case \"$*\" in\n" +
		"*resize-window*) echo '1'; exit 0;;\n" +
		"*display-message*) echo '1 100 30 100 30 0'; exit 0;;\n" +
		"*list-clients*) echo '0'; exit 0;;\n" +
		"*set-window-option*) exit 0;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}

	err := driver.Resize("x1", 80, 24)
	if !errors.Is(err, ErrClientAttached) {
		t.Fatalf("Resize error = %v, want ErrClientAttached", err)
	}
	logged, err := os.ReadFile(callLog)
	if err != nil {
		t.Fatalf("read call log: %v", err)
	}
	if !strings.Contains(string(logged), "set-window-option -t am_x1 window-size latest") {
		t.Fatalf("Resize did not restore automatic sizing after mid-resize attach:\n%s", logged)
	}
}

// If querying attached clients fails while session_attached is non-zero,
// Resize must return the error instead of falling through to resize-window.
func TestResizePropagatesClientQueryFailure(t *testing.T) {
	dir := t.TempDir()
	callLog := filepath.Join(dir, "calls")
	stub := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + ShellQuote(callLog) + "\n" +
		"case \"$*\" in\n" +
		"*display-message*) echo '1 100 30 100 30 1'; exit 0;;\n" +
		"*list-clients*) echo 'client query failed' >&2; exit 1;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}

	err := driver.Resize("x1", 80, 24)
	if err == nil || !strings.Contains(err.Error(), "client query failed") {
		t.Fatalf("Resize error = %v, want client query failure", err)
	}
	logged, err := os.ReadFile(callLog)
	if err != nil {
		t.Fatalf("read call log: %v", err)
	}
	if strings.Contains(string(logged), "resize-window") {
		t.Fatalf("Resize mutated window after client query failed:\n%s", logged)
	}
}

func TestPanesPropagatesNonNoServerError(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 'unexpected tmux failure' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}
	if _, err := driver.Panes(); err == nil || !strings.Contains(err.Error(), "unexpected tmux failure") {
		t.Fatalf("Panes error = %v, want wrapped unexpected failure", err)
	}
}

func TestPanesErrorsOnMissingBoundary(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 'am_a 0 123 80 24 0 1 /dev/pts/1'\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}
	if _, err := driver.Panes(); err == nil || !strings.Contains(err.Error(), "expected 2 boundaries") {
		t.Fatalf("Panes error = %v, want missing boundary error", err)
	}
}

func TestResizeErrorsOnMalformedPostResizeAttachedCount(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"*resize-window*) echo 'not-a-number'; exit 0;;\n" +
		"*display-message*) echo '1 100 30 100 30 0'; exit 0;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}
	if err := driver.Resize("x1", 80, 24); err == nil || !strings.Contains(err.Error(), "attached count") {
		t.Fatalf("Resize error = %v, want malformed attached count error", err)
	}
}
