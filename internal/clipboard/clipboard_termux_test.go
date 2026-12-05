package clipboard

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyCommandOnAndroidUsesTermuxClipboardSet(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(string) string { return "" }
	lookPath = func(name string) (string, error) {
		if name == "termux-clipboard-set" {
			return "/data/data/com.termux/files/usr/bin/termux-clipboard-set", nil
		}
		return "", errors.New("not found")
	}
	name, args, ok := copyCommand()
	if !ok || name != "termux-clipboard-set" || len(args) != 0 {
		t.Fatalf("copyCommand() = %q %v %v, want termux-clipboard-set", name, args, ok)
	}
}

func TestCopyCommandOnAndroidFallsBackToOSC52WithoutTermuxAPI(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(string) string { return "" }
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if name, _, ok := copyCommand(); ok {
		t.Fatalf("copyCommand() = %q, want no command (OSC 52 fallback)", name)
	}
}

func TestSaveImageOnAndroidRequiresDisplay(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(string) string { return "" }
	if _, err := SaveImage(); err == nil || !strings.Contains(err.Error(), "display server") {
		t.Fatalf("SaveImage() err = %v, want display server hint", err)
	}
}

func TestSaveImageOnAndroidPreservesOperationalErrors(t *testing.T) {
	defer restore()()
	goos = "android"
	getenv = func(key string) string {
		if key == "DISPLAY" {
			return ":0"
		}
		return ""
	}
	lookPath = func(name string) (string, error) {
		if name == "xclip" {
			return "/usr/bin/xclip", nil
		}
		return "", errors.New("not found")
	}
	// Point TMPDIR at a regular file so pastesDir creation fails operationally.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", blocker)
	_, err := SaveImage()
	if err == nil || errors.Is(err, ErrNoImage) {
		t.Fatalf("SaveImage() err = %v, want operational error rather than ErrNoImage", err)
	}
}

func TestWritePasteFromCmdPreservesPathAndExecErrors(t *testing.T) {
	defer restore()()
	isolateTempDir(t)

	pathErr := &fs.PathError{Op: "open", Path: "/tmp/p", Err: fs.ErrPermission}
	runCmdToFile = func(string, string, ...string) error { return pathErr }
	if _, err := writePasteFromCmd("png", "xclip"); !errors.Is(err, pathErr) {
		t.Fatalf("writePasteFromCmd path error = %v, want %v", err, pathErr)
	}
	requirePastesDirEmpty(t)

	execErr := &exec.Error{Name: "xclip", Err: exec.ErrNotFound}
	runCmdToFile = func(string, string, ...string) error { return execErr }
	if _, err := writePasteFromCmd("png", "xclip"); !errors.Is(err, execErr) {
		t.Fatalf("writePasteFromCmd exec error = %v, want %v", err, execErr)
	}
	requirePastesDirEmpty(t)
}

func TestCopyPasteExclusive(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "paste-src.png")
	if err := os.WriteFile(src, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(dir, "paste-dst.png")
	if err := copyPasteExclusive(src, dst); err != nil {
		t.Fatalf("copyPasteExclusive: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "png-bytes" {
		t.Fatalf("copied data = %q, err = %v", got, err)
	}

	if err := copyPasteExclusive(src, dst); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing dst err = %v, want fs.ErrExist", err)
	}

	missingDst := filepath.Join(dir, "paste-missing.png")
	if err := copyPasteExclusive(filepath.Join(dir, "no-such-src.png"), missingDst); err == nil {
		t.Fatal("expected error for missing src")
	}
	if _, err := os.Stat(missingDst); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing src left file at dst: err = %v", err)
	}
}

func TestLinkPasteFallsBackToCopyOnPermissionDenied(t *testing.T) {
	defer restore()()
	dir := t.TempDir()
	src := filepath.Join(dir, "paste-1.png")
	if err := os.WriteFile(src, []byte("copied-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkFile = func(oldname, newname string) error {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: fs.ErrPermission}
	}
	copied, err := LinkPaste(src)
	if err != nil {
		t.Fatalf("LinkPaste fallback: %v", err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(copied)
	if err != nil || string(got) != "copied-payload" {
		t.Fatalf("copied file = %q, err = %v", got, err)
	}
}
