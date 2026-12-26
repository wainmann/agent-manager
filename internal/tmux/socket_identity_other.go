//go:build !windows

package tmux

import "os"

// Unix os.Stat records the device and inode at once, which is what
// os.SameFile compares.
func statSocketFile(path string) (os.FileInfo, error) {
	return os.Stat(path)
}
