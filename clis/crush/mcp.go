package crush

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/mcpreg"
)

// addMCP keeps the manager's registration in a marked block of the
// configuration Crush reads. The session id is taken from the environment
// at each launch rather than stored, so one block serves every row.
func addMCP(ctx context.Context, exe, _, command string, env map[string]string, cwd string) (string, error) {
	// Crush's shared backend would bind all MCP calls in one directory to
	// the first managed row that started it, so a session runs on its own.
	env["CRUSH_CLIENT_SERVER"] = "0"
	if err := register(ctx, exe, env, cwd); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", &mcpreg.TimeoutError{Tool: "crush", Limit: mcpreg.RegistrationTimeout}
		}
		return "", err
	}
	return command, nil
}

// register rewrites the file for the block, and refuses a registration of
// the user's own that would stand beside it.
func register(ctx context.Context, exe string, env map[string]string, cwd string) error {
	return update(ctx, env, cwd, func(data []byte) ([]byte, error) {
		updated, err := withServer(data, exe)
		if err != nil {
			return nil, err
		}
		return updated, checkManualEntries(data)
	})
}

var mcpBlock = block{Name: "agent-manager MCP registration"}

// A manual registration is read by the start of its line, and accepted
// only in the form the manager writes it, alone on its line: what follows
// it there is not read, and a declaration there would be the one Crush
// keeps. Bash reads a line by rules a reader of this size cannot carry,
// and each attempt to read a little more of them took an entry that
// forwards nothing for one that does, or refused one that forwards. What
// the guard does not read is Crush's to settle: a later declaration wins,
// and the managed block is the file's last, so only a declaration written
// below it, or in a crushrc of the project's own, replaces it. A
// registration refused costs the line it was written on.
var (
	// manualDeclaration finds a line that begins a declaration of the
	// server, so that one written in another form is refused rather than
	// left to replace the managed block.
	manualDeclaration = regexp.MustCompile(`^mcp[\t ]+add[\t ]+(?:agent-manager|'agent-manager'|"agent-manager")(?:$|[\s;|&])`)
	// forwardedRegistration is the entry the manager writes, up to the
	// session id it forwards. The path is plain, or quoted the way the
	// manager quotes it.
	forwardedRegistration = regexp.MustCompile(`^mcp[\t ]+add[\t ]+(?:agent-manager|'agent-manager'|"agent-manager")[\t ]+--type[\t ]+stdio[\t ]+--command[\t ]+([\w@%+=:,./~-]+|'[^']*(?:'"'"'[^']*)*')[\t ]+--args[\t ]+mcp[\t ]+--env[\t ]+AGENT_MANAGER_SESSION_ID[\t ]+"\$\{AGENT_MANAGER_SESSION_ID:-\}"`)
)

func checkManualEntries(data []byte) error {
	entries := manualEntries(data)
	if len(entries) > 1 {
		return errors.New("multiple agent-manager MCP entries found; keep only one")
	}
	start, _, err := mcpBlock.Range(string(data))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		forwarded := forwardedRegistration.FindStringIndex(entry)
		if forwarded == nil {
			return errors.New("the agent-manager MCP entry must forward AGENT_MANAGER_SESSION_ID as the managed block does; replace it with the managed block")
		}
		if strings.TrimSpace(entry[forwarded[1]:]) != "" {
			return errors.New("the agent-manager MCP entry must be written as the managed block writes it, on a line of its own; replace it with the managed block")
		}
		if start >= 0 {
			return errors.New("a manual agent-manager MCP entry coexists with the managed block; remove one declaration")
		}
	}
	return nil
}

func manualEntries(data []byte) []string {
	var entries []string
	managed := false
	for _, line := range logicalLines(data) {
		if mcpBlock.IsBegin(line) {
			managed = true
			continue
		}
		if mcpBlock.IsEnd(line) {
			managed = false
			continue
		}
		if !managed && manualDeclaration.MatchString(line) {
			entries = append(entries, line)
		}
	}
	return entries
}

// logicalLines joins the lines a trailing backslash continues, as Bash
// removes that backslash and its newline. Only the line's last byte
// continues it: one a space follows escapes that space instead. The next
// line keeps its leading whitespace, which still separates words. A comment
// continues nothing, and a marker line is never folded into another.
func logicalLines(data []byte) []string {
	var lines []string
	continuing := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		marker := mcpBlock.IsBegin(line) || mcpBlock.IsEnd(line)
		if continuing && !marker {
			lines[len(lines)-1] = strings.TrimSuffix(lines[len(lines)-1], "\\") + strings.TrimRight(line, " \t")
		} else {
			lines = append(lines, strings.TrimSpace(line))
		}
		continuing = !strings.HasPrefix(strings.TrimSpace(line), "#") && strings.HasSuffix(line, "\\")
	}
	return lines
}

func withServer(data []byte, exe string) ([]byte, error) {
	text := string(data)
	start, stop, err := mcpBlock.Range(text)
	if err != nil {
		return nil, err
	}
	block := mcpBlock.Begin() + "\n" + mcpEntry(exe) + "\n" + mcpBlock.End()
	if start >= 0 {
		return []byte(text[:start] + block + text[stop:]), nil
	}
	if len(manualEntries(data)) > 0 {
		return data, nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text + block + "\n"), nil
}

// mcpEntry is the registration the manager writes. The session id
// falls back to empty: crush started by hand has no launch to export it,
// and under a set -u in the user's own crushrc a bare reference would
// stop the file there and keep crush from starting.
func mcpEntry(exe string) string {
	return "mcp add agent-manager --type stdio --command " + shellQuote(exe) +
		" --args mcp --env " + hooks.EnvSessionID + " \"${" + hooks.EnvSessionID + ":-}\""
}
