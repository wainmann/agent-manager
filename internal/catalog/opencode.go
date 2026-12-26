package catalog

import (
	"context"
	"maps"
	"os"
	"regexp"
	"strings"

	"github.com/YoanWai/agent-manager/internal/tmux"
)

// opencodeModel is one row of `opencode models`: provider/model, the form
// its launch takes. A model id can hold slashes of its own.
var opencodeModel = regexp.MustCompile(`^[^\s/]+/\S+$`)

// opencode's server answers the list before its plugins have settled on a
// cold start, and says so; the next ask lands after they have.
const opencodeSettling = "did not finish activating"

const opencodeAsks = 3

// `opencode models` names no default and no labels, so the picker shows ids.
func readOpencode(ctx context.Context, command, dir string, vars map[string]string) (Catalog, error) {
	vars = forNextSession(vars)
	for ask := 1; ; ask++ {
		cat, err := askOpencode(ctx, command, dir, vars)
		if err == nil || ask == opencodeAsks || !strings.Contains(err.Error(), opencodeSettling) {
			return cat, err
		}
	}
}

// forNextSession hides the config of the session this process runs in, if
// any, since the session the list is for launches without it.
func forNextSession(vars map[string]string) map[string]string {
	next := map[string]string{}
	for _, name := range []string{"OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT"} {
		if os.Getenv(name) != "" {
			next[name] = tmux.UserEnv(name)
		}
	}
	maps.Copy(next, vars)
	return next
}

func askOpencode(ctx context.Context, command, dir string, vars map[string]string) (Catalog, error) {
	ids, err := printedRows(ctx, command, dir, vars, opencodeModel)
	if err != nil {
		return Catalog{}, err
	}
	var cat Catalog
	for _, id := range ids {
		cat.Models = append(cat.Models, Model{ID: id})
	}
	return cat, nil
}
