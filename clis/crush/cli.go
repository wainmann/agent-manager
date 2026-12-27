// Package crush is everything agent-manager knows about Crush.
package crush

import (
	_ "embed"

	"github.com/YoanWai/agent-manager/internal/config"
)

//go:embed cli.toml
var definition string

func CLI() (config.CLI, error) {
	return config.ReadCLI(definition, config.Adapter{
		Leave:       leave,
		MCP:         addMCP,
		Saved:       saved,
		StatusHooks: wireHooks,
	})
}
