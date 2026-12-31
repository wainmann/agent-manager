//go:build !windows

package launch

import (
	"bytes"
	"encoding/json"

	"github.com/YoanWai/agent-manager/internal/tmux"
)

// claudeConfigArg is how Claude's adapter hands it a generated config on
// Unix: compact inline JSON in place of the file's path.
func claudeConfigArg(_ string, content []byte) string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, content); err != nil {
		panic(err)
	}
	return tmux.ShellQuote(compact.String())
}
