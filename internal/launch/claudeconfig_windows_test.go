//go:build windows

package launch

import "github.com/YoanWai/agent-manager/internal/tmux"

// claudeConfigArg is how Claude's adapter hands it a generated config on
// Windows: the file's path.
func claudeConfigArg(path string, _ []byte) string {
	return tmux.ShellQuote(path)
}
