//go:build linux

package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishExclusive(t *testing.T) {
	t.Run("missing src passes error through", func(t *testing.T) {
		dir := t.TempDir()
		err := publishExclusive(filepath.Join(dir, "missing"), filepath.Join(dir, "dst"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("publishExclusive(missing) = %v, want fs.ErrNotExist", err)
		}
	})

	t.Run("existing dst returns ErrExist", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "src")
		dst := filepath.Join(dir, "dst")
		if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := publishExclusive(src, dst); !errors.Is(err, fs.ErrExist) {
			t.Fatalf("publishExclusive(existing) = %v, want fs.ErrExist", err)
		}
		if got, _ := os.ReadFile(dst); string(got) != "old" {
			t.Fatalf("dst overwritten with %q", got)
		}
	})

	t.Run("renameat2 fallback publishes and maps EEXIST", func(t *testing.T) {
		origLink := linkFile
		t.Cleanup(func() { linkFile = origLink })
		linkFile = func(oldname, newname string) error {
			return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: fs.ErrPermission}
		}

		dir := t.TempDir()
		src := filepath.Join(dir, "src")
		dst := filepath.Join(dir, "dst")
		if err := os.WriteFile(src, []byte("published"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := publishExclusive(src, dst); err != nil {
			t.Fatalf("publishExclusive fallback: %v", err)
		}
		if got, err := os.ReadFile(dst); err != nil || string(got) != "published" {
			t.Fatalf("dst = %q, err = %v", got, err)
		}

		src2 := filepath.Join(dir, "src2")
		if err := os.WriteFile(src2, []byte("second"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := publishExclusive(src2, dst); !errors.Is(err, fs.ErrExist) {
			t.Fatalf("renameat2 existing dst = %v, want fs.ErrExist", err)
		}
		if got, _ := os.ReadFile(dst); string(got) != "published" {
			t.Fatalf("dst overwritten on EEXIST with %q", got)
		}
	})
}
