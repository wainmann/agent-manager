//go:build linux

package atomicfile

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

var linkFile = os.Link

// publishExclusive atomically publishes a completed temporary file at dst
// without replacing an existing file. It prefers os.Link and falls back to
// renameat2(RENAME_NOREPLACE) where SELinux blocks link(2) (such as Android).
func publishExclusive(src, dst string) error {
	err := linkFile(src, dst)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return &os.LinkError{Op: "rename", Old: src, New: dst, Err: fs.ErrExist}
		}
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: err}
	}
	return nil
}
