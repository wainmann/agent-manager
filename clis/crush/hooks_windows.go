//go:build windows

package crush

import "github.com/YoanWai/agent-manager/internal/sessionreport"

// Crush would have to run its lifecycle hooks under PowerShell with the
// launch environment and the reporter's process identity kept, which it
// does not, so a Windows launch wires none and reads the pane instead.
var wireHooks func(sessionreport.Target, string, map[string]string) (string, string, error)
