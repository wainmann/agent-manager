package ui

import (
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/keybind"
	"github.com/YoanWai/agent-manager/internal/keybind/keybindtest"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

func TestFooterBulkActionsConfirmAcrossGroups(t *testing.T) {
	t.Parallel()
	for _, swap := range []bool{false, true} {
		alpha := store.Session{ID: "a", Name: "alpha", Group: "work", Status: status.Idle}
		beta := store.Session{ID: "b", Name: "beta", Status: status.Idle}
		m := &Model{rail: railModelFromRows([]treeRow{{isGroup: true, group: "work"}, {sess: alpha}, {sess: beta}}, 2)}
		m.layout.width, m.layout.height = 160, 40
		m.services.listKeys = keybind.DefaultList()
		m.workspace.sessions = []store.Session{alpha, beta}
		m.workspace.panes = map[string]tmux.Pane{"a": {PID: 1}, "b": {PID: 2}}
		kill, killAll, reviveAll := "x kill", "X kill all", "V revive all"
		if swap {
			m.services.listKeys = m.services.listKeys.
				With(keybind.Kill, keybindtest.Binding(t, "X")).With(keybind.KillAll, keybindtest.Binding(t, "x")).
				With(keybind.Revive, keybindtest.Binding(t, "V")).With(keybind.ReviveAll, keybindtest.Binding(t, "v"))
			kill, killAll, reviveAll = "X kill", "x kill all", "v revive all"
		}

		check := func(label, prompt string, count int) {
			t.Helper()
			m = clickLabel(t, m, label)
			target := pendingConfirm(m)
			if !confirmOpen(m) || !strings.Contains(target.prompt.Label, prompt) || len(target.lifecycle.Sessions) != count {
				t.Fatalf("click %q: got %+v, want %q and %d targets", label, target, prompt, count)
			}
			m = clickLabel(t, m, "n/esc cancel")
			if !m.onList() || confirmOpen(m) {
				t.Fatalf("cancel after %q left the confirmation open", label)
			}
		}
		check(kill, "kill beta", 1)
		check(killAll, "kill every live session (2)", 2)
		m.workspace.panes = nil
		for i := range m.workspace.sessions {
			m.workspace.sessions[i].Status = status.Dead
		}
		check(reviveAll, "revive every dead session (2)", 2)
	}
}
