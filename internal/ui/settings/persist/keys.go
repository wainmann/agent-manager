package persist

import (
	"fmt"

	"github.com/YoanWai/agent-manager/internal/keybind"
	tea "github.com/charmbracelet/bubbletea"
)

// KeySaver writes one key table; tests script a failing write through it.
type KeySaver func(table keybind.Table) error

// KeysRequest is the key tables the picker changed, in the order they
// commit.
type KeysRequest struct {
	Tables []keybind.Table
}

// KeysResult counts the tables that landed; a failure stops the save, so
// they are the request's first Committed tables.
type KeysResult struct {
	Committed int
}

type KeysRoot interface {
	ReportErr(text string)
	SaveKeys(tables []keybind.Table) tea.Cmd
}

func RunKeys(request KeysRequest, save KeySaver) (KeysResult, error) {
	result := KeysResult{}
	for _, table := range request.Tables {
		if err := save(table); err != nil {
			return result, fmt.Errorf("key save committed %d of %d writes: %w", result.Committed, len(request.Tables), err)
		}
		result.Committed++
	}
	return result, nil
}

// ApplyKeys puts the committed tables to work, so a partial save still
// leaves the runtime on what the store holds.
func ApplyKeys(root KeysRoot, request KeysRequest, result KeysResult, err error) tea.Cmd {
	cmd := root.SaveKeys(request.Tables[:result.Committed])
	if err != nil {
		root.ReportErr(err.Error())
	}
	return cmd
}

// Expected is the tables the store will hold once the queued key saves
// land, running first, so a picker submits only what is still different.
// Each table is replaced by the last queued table of its scope.
func Expected(tables []keybind.Table, queued []KeysRequest) []keybind.Table {
	expected := make([]keybind.Table, len(tables))
	copy(expected, tables)
	for _, request := range queued {
		for _, pending := range request.Tables {
			for i, keys := range expected {
				if keys.Scope() == pending.Scope() {
					expected[i] = pending
				}
			}
		}
	}
	return expected
}
