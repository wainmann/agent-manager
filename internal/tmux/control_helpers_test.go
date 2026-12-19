package tmux

import (
	"os"
	"path/filepath"
	"testing"
)

func setProbeSocket(t *testing.T, control *Control) {
	t.Helper()
	control.socketFile = filepath.Join(t.TempDir(), "socket")
	if err := os.WriteFile(control.socketFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := statSocketFile(control.socketFile)
	if err != nil {
		t.Fatal(err)
	}
	control.socketInfo = info
}
