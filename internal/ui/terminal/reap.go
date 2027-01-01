package terminal

import (
	"os/exec"
	"time"
)

// StartReaped starts cmd without waiting for it and reaps it in the
// background. The manager runs for days at a time; a child started and never
// waited on stays behind as a zombie, one per launch, until the manager exits.
func StartReaped(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// StartWatched is StartReaped for a command that should finish at once: it
// reports how cmd ended, or nil when it is still running after grace.
func StartWatched(cmd *exec.Cmd, grace time.Duration) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		return err
	case <-time.After(grace):
		return nil
	}
}
