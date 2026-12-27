package crush

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/YoanWai/agent-manager/internal/sessionreport"
	"github.com/YoanWai/agent-manager/internal/status"
)

// leave keeps the manager out of the configuration for a session a caller
// spawned under a relative configuration directory: the directory the
// caller chose would decide where the manager writes. Every launch of
// Crush runs on its own backend, since a shared one would give the session
// the identity of the row that started it.
func leave(spawnedBy string, env map[string]string) string {
	env["CRUSH_CLIENT_SERVER"] = "0"
	if spawnedBy == "" || !underDirectory(env) {
		return ""
	}
	return "crush's configuration directory is relative, so the directory session " + spawnedBy + " chose would decide where the manager writes"
}

// hookWait is how long a launch waits for the configuration, which every
// writer of it holds under a lock, before the agent starts without its hooks.
var hookWait = 2 * time.Minute

// addHooks keeps the lifecycle hooks in a marked block of the configuration
// Crush reads and starts the row on idle, which its first hook then
// replaces. It wires nothing once the registration has just waited the
// same lock out.
func addHooks(target sessionreport.Target, command string, env map[string]string) (string, string, error) {
	if target.Registration != "" {
		return "", target.Registration, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), hookWait)
	defer cancel()
	track := sessionreport.HookCommand(target, "session_id") + " " + sessionreport.SpawnedFlag
	if err := update(ctx, env, target.Cwd, func(data []byte) ([]byte, error) {
		return withReporting(data, track)
	}); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Sprintf("%s's configuration stayed locked for %s", "crush", hookWait), nil
		}
		return "", "", err
	}
	if err := os.WriteFile(target.StatusFile, []byte(status.Idle), 0o644); err != nil {
		return "", "", err
	}
	return command, "", nil
}

var reportBlock = block{Name: "agent-manager conversation reporting"}

// withReporting keeps both lifecycle hooks in Crush's global Bash
// configuration. SessionStart names a new conversation; TurnStart names the
// conversation after an interactive resume or picker switch.
func withReporting(data []byte, command string) ([]byte, error) {
	text := string(data)
	start, stop, err := reportBlock.Range(text)
	if err != nil {
		return nil, err
	}
	block := reportBlock.Begin() + "\n" +
		"hook add SessionStart --name agent-manager --command " + shellQuote(command+" --state idle --state-event start") + "\n" +
		"hook add SessionEnd --name agent-manager --command " + shellQuote("rm -f \"${AGENT_MANAGER_STATUS_FILE}\"") + "\n" +
		"hook add TurnStart --name agent-manager --command " + shellQuote(command+" --state working --state-event start") + "\n" +
		"hook add TurnEnd --name agent-manager --command " + shellQuote(command+" --state finished --state-event end") + "\n" +
		"hook add StopFailure --name agent-manager --command " + shellQuote(command+" --state errored --state-event end") + "\n" +
		"hook add Interrupt --name agent-manager --command " + shellQuote(command+" --state idle --state-event end") + "\n" +
		reportBlock.End()
	if start >= 0 {
		return []byte(text[:start] + block + text[stop:]), nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text + block + "\n"), nil
}
