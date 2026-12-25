package persist

import (
	"errors"
	"testing"

	"github.com/YoanWai/agent-manager/internal/keybind"
	tea "github.com/charmbracelet/bubbletea"
)

type keysRoot struct {
	saved []keybind.Table
	err   string
}

func (r *keysRoot) ReportErr(text string) { r.err = text }

func (r *keysRoot) SaveKeys(tables []keybind.Table) tea.Cmd {
	r.saved = tables
	return nil
}

// A queued save stands in for its own scope only, and the last one queued
// for a scope wins.
func TestExpectedTakesTheLastQueuedTableOfEachScope(t *testing.T) {
	session, list := keybind.DefaultSession(), keybind.DefaultList()
	first := list.With(keybind.Help, keybind.Binding{})
	last := list.With(keybind.Quit, keybind.Binding{})
	got := Expected([]keybind.Table{session, list}, []KeysRequest{{Tables: []keybind.Table{first}}, {Tables: []keybind.Table{last}}})
	if !got[0].Equal(session) || !got[1].Equal(last) {
		t.Fatalf("expected = %v", got)
	}
}

// A failed write still puts the tables that landed to work.
func TestApplyKeysAppliesTheCommittedTables(t *testing.T) {
	root := &keysRoot{}
	request := KeysRequest{Tables: []keybind.Table{keybind.DefaultList(), keybind.DefaultSession()}}
	ApplyKeys(root, request, KeysResult{Committed: 1}, errors.New("scripted"))
	if len(root.saved) != 1 || root.saved[0].Scope() != keybind.ScopeList || root.err != "scripted" {
		t.Fatalf("saved %v, err %q", root.saved, root.err)
	}
}

// A key save writes its tables in request order and stops on the first
// failure.
func TestRunKeysCommitsInRequestOrder(t *testing.T) {
	var order []string
	save := func(table keybind.Table) error {
		order = append(order, table.Scope())
		if table.Scope() == keybind.ScopeList {
			return errors.New("scripted list failure")
		}
		return nil
	}
	result, err := RunKeys(KeysRequest{Tables: []keybind.Table{keybind.DefaultSession(), keybind.DefaultList(), keybind.DefaultSession()}}, save)
	if err == nil {
		t.Fatal("expected the list write to fail")
	}
	if result.Committed != 1 {
		t.Fatalf("committed %d tables, want only the session", result.Committed)
	}
	if len(order) != 2 || order[0] != keybind.ScopeSession || order[1] != keybind.ScopeList {
		t.Fatalf("write order %v, want session then list, then stop", order)
	}
}
