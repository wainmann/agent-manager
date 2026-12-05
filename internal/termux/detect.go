// Package termux reports whether the process runs under Termux on Android
// and resolves Termux-specific runtime paths.
package termux

import (
	"os"
	"path/filepath"
	"strings"
)

var (
	getenv = os.Getenv
	stat   = os.Stat
)

// Detect reports whether this process is running in a Termux environment.
func Detect() bool {
	if getenv("TERMUX_VERSION") != "" {
		return true
	}
	prefix := getenv("PREFIX")
	return prefix == "/data/data/com.termux/files/usr" ||
		strings.HasPrefix(prefix, "/data/data/com.termux/")
}

// Prefix returns the Termux usr prefix when set.
func Prefix() string {
	return getenv("PREFIX")
}

// CacheDir returns the short Termux app cache directory (e.g.
// /data/data/com.termux/cache) when present, or empty outside Termux.
func CacheDir() string {
	if !Detect() {
		return ""
	}
	prefix := Prefix()
	if prefix == "" {
		return ""
	}
	cache := filepath.Join(filepath.Dir(filepath.Dir(prefix)), "cache")
	if info, err := stat(cache); err == nil && info.IsDir() {
		return cache
	}
	return ""
}

// TmuxSocketDir returns the default socket base directory Termux's tmux
// uses when TMUX_TMPDIR is unset, or empty outside Termux.
func TmuxSocketDir() string {
	if !Detect() {
		return ""
	}
	if prefix := Prefix(); prefix != "" {
		varRun := filepath.Join(prefix, "var", "run")
		if info, err := stat(varRun); err == nil && info.IsDir() {
			return varRun
		}
	}
	return os.TempDir()
}
