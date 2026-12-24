package opencode

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/YoanWai/agent-manager/internal/atomicfile"
	"github.com/YoanWai/agent-manager/internal/hooks"
	"github.com/YoanWai/agent-manager/internal/mcpreg"
)

func mcpConfig(exe string) []byte {
	config := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"mcp": map[string]any{
			mcpreg.ServerName: map[string]any{
				"type":    "local",
				"command": []string{exe, "mcp"},
				"enabled": true,
				"environment": map[string]string{
					hooks.EnvSessionID: "{env:" + hooks.EnvSessionID + "}",
				},
			},
		},
	}
	data, _ := json.MarshalIndent(config, "", "  ")
	return data
}

func addMCP(_ context.Context, exe, hooksDir, command string, env map[string]string) (string, error) {
	path := filepath.Join(hooksDir, "mcp-opencode.json")
	if err := atomicfile.WriteIfChanged(path, mcpConfig(exe), 0o644); err != nil {
		return "", err
	}
	env["OPENCODE_CONFIG"] = path
	return command, nil
}
