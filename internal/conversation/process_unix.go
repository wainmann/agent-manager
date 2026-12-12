//go:build !windows

package conversation

import (
	"os"
	"syscall"
)

// Alive reports whether a process owned by this user runs under pid. EPERM
// means the OS recycled pid to another user's process (for example a system
// daemon or another Android app UID), which cannot be an agent this manager
// launched.
func Alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// lockFile takes an exclusive lock on file, held until it is closed.
func lockFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
}
