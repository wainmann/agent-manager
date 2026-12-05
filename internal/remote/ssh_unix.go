//go:build unix

package remote

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// killGroup runs ssh in a process group of its own and ends the whole group
// at the deadline, since a ProxyCommand or ProxyJump helper outlives a
// killed ssh.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// sharing runs every call to a host over one master connection, kept a
// minute past the last, so a poll does not open a new connection each time.
func sharing(controlDir string) []string {
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=60",
		"-o", "ControlPath=" + filepath.Join(controlDir, "%C"),
	}
}

// maxControlSocketPath is the usable Unix domain socket path budget including
// OpenSSH's 40-byte %C hash and muxserver_listen's 17-byte temporary suffix.
const maxControlSocketPath = 103

// prepareSharing makes the directory the master's socket lives in after
// verifying the resulting ControlPath fits within the Unix socket limit.
func prepareSharing(controlDir string) error {
	// %C expands to 40 hex chars, plus muxserver_listen's "." + 16-char suffix.
	if worst := len(controlDir) + 1 + 40 + 17; worst > maxControlSocketPath {
		return fmt.Errorf("SSH control socket path under %s would be %d bytes (limit %d)", controlDir, worst, maxControlSocketPath)
	}
	return ensureControlDir(controlDir)
}

// writableDir reports whether path exists as a directory this process can
// create entries in. Android exposes /tmp as 0771 owned by shell:shell, so
// os.Stat alone would pick an unwritable directory over os.TempDir.
func writableDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	return unix.Access(path, unix.W_OK|unix.X_OK) == nil
}
