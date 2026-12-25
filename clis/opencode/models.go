package opencode

import (
	"context"
	"regexp"
	"strings"

	"github.com/YoanWai/agent-manager/internal/catalog"
)

// modelRow is one row of `opencode models`: provider/model, the form its
// launch takes. A model id can hold slashes of its own.
var modelRow = regexp.MustCompile(`^[^\s/]+/\S+$`)

// opencode's server answers the list before its plugins have settled on a
// cold start, and says so; the next ask lands after they have.
const settling = "did not finish activating"

const asks = 3

// `opencode models` names no default and no labels, so the picker shows ids.
func readModels(ctx context.Context, command, dir string, vars map[string]string) (catalog.Catalog, error) {
	for ask := 1; ; ask++ {
		cat, err := askModels(ctx, command, dir, vars)
		if err == nil || ask == asks || !strings.Contains(err.Error(), settling) {
			return cat, err
		}
	}
}

func askModels(ctx context.Context, command, dir string, vars map[string]string) (catalog.Catalog, error) {
	ids, err := catalog.PrintedRows(ctx, command, dir, vars, modelRow)
	if err != nil {
		return catalog.Catalog{}, err
	}
	var cat catalog.Catalog
	for _, id := range ids {
		cat.Models = append(cat.Models, catalog.Model{ID: id})
	}
	return cat, nil
}
