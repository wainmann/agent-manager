package crush

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/YoanWai/agent-manager/internal/agentsession"
)

// showTimeout bounds one ask of Crush for a conversation.
const showTimeout = 15 * time.Second

// saved says whether Crush holds conversation id, which an explicit resume
// id names. The caller's profile selects the same store as the agent launch.
func saved(id string, launch agentsession.Launch) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), showTimeout)
	defer cancel()
	env := make(agentsession.Env, len(launch.Env)+1)
	for key, value := range launch.Env {
		env[key] = value
	}
	env["CRUSH_CLIENT_SERVER"] = "0"
	cmd := env.Command(ctx, "crush", "session", "show", id, "--json")
	cmd.Dir = launch.Cwd
	out, err := cmd.Output()
	if err != nil {
		detail := out
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			detail = append(detail, exitErr.Stderr...)
		}
		if bytes.Contains(detail, []byte("session not found")) {
			return false, nil
		}
		return false, fmt.Errorf("crush session show: %w", agentsession.ListError(err, detail))
	}
	var document struct {
		Meta struct {
			UUID string `json:"uuid"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(out, &document); err != nil {
		return false, fmt.Errorf("crush session show: %w", agentsession.ListError(err, out))
	}
	return document.Meta.UUID == id, nil
}
