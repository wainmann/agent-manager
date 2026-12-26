package sessioncmd

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/YoanWai/agent-manager/internal/store"
)

// Reordered is where a session or group stands among its siblings after a
// reorder.
type Reordered struct {
	Kind     string `json:"kind" jsonschema:"session or group"`
	Target   string `json:"target" jsonschema:"the session id or group path that moved"`
	Position int    `json:"position" jsonschema:"0-based place among its siblings, in the order the list shows them"`
	Siblings int    `json:"siblings" jsonschema:"how many rows share its level, itself included"`
}

// Reorder moves a session or a group among its siblings and persists the
// order, the way K and J do: delta steps of one row when to is negative,
// otherwise to the 0-based position to. A session counts its unarchived
// siblings under the same group and parent, and a group its unarchived
// siblings, as the active list shows them.
func (s *Sessions) Reorder(sessionID, target string, delta, to int) (Reordered, error) {
	target = strings.TrimSpace(target)
	runtime, err := s.open()
	if err != nil {
		return Reordered{}, err
	}
	defer runtime.Close()
	if _, err := runtime.optionalCaller(sessionID); err != nil {
		return Reordered{}, err
	}
	sess, err := runtime.store.Get(target)
	switch {
	case err == nil:
		if sess.Archived {
			return Reordered{}, fmt.Errorf("session %s is archived; restore it before reordering", sess.ID)
		}
		result := Reordered{Kind: "session", Target: sess.ID}
		position := func() (int, int, error) { return runtime.sessionPosition(sess) }
		step := func(delta int) (bool, error) { return runtime.store.ReorderSession(sess.ID, delta, false) }
		result.Position, result.Siblings, err = reorderSteps(position, step, delta, to, "session")
		return result, err
	case !errors.Is(err, sql.ErrNoRows):
		return Reordered{}, err
	}
	path := strings.Trim(target, "/")
	if path == "" {
		return Reordered{}, errors.New("the root group stays at the top of the list")
	}
	groups, err := runtime.store.Groups()
	if err != nil {
		return Reordered{}, err
	}
	if !slices.ContainsFunc(groups, func(group store.Group) bool { return group.Name == path }) {
		return Reordered{}, fmt.Errorf("%q is neither a session id nor a group; call %s or %s for current ones", target, runtime.words.ListSessions, runtime.words.ListGroups)
	}
	if store.EffectivelyArchived(store.ArchivedGroups(groups), path) {
		return Reordered{}, fmt.Errorf("group %q is archived; restore it before reordering", path)
	}
	result := Reordered{Kind: "group", Target: path}
	position := func() (int, int, error) { return runtime.groupPosition(path) }
	step := func(delta int) (bool, error) { return runtime.store.ReorderGroup(path, delta) }
	result.Position, result.Siblings, err = reorderSteps(position, step, delta, to, "group")
	return result, err
}

func reorderSteps(position func() (int, int, error), step func(int) (bool, error), delta, to int, what string) (int, int, error) {
	index, count, err := position()
	if err != nil {
		return 0, 0, err
	}
	if to >= 0 {
		if to >= count {
			return 0, 0, fmt.Errorf("position %d is past the last of the %d %ss at its level; positions start at 0", to, count, what)
		}
		delta = to - index
	}
	for delta != 0 {
		direction, edge := 1, "bottom"
		if delta < 0 {
			direction, edge = -1, "top"
		}
		moved, err := step(direction)
		if err != nil {
			return 0, 0, err
		}
		if !moved {
			return 0, 0, fmt.Errorf("%s already at the %s of its level", what, edge)
		}
		delta -= direction
	}
	return position()
}

func (r *runtime) sessionPosition(sess store.Session) (int, int, error) {
	listed, err := r.store.ListSessions(false)
	if err != nil {
		return 0, 0, err
	}
	index, count := -1, 0
	for _, sibling := range listed {
		if sibling.Group != sess.Group || sibling.ParentID != sess.ParentID {
			continue
		}
		if sibling.ID == sess.ID {
			index = count
		}
		count++
	}
	return index, count, nil
}

// groupPosition counts stored sibling groups only; an ancestor the list draws
// from a nested path but never stored is not a sibling here, as in
// store.ReorderGroup.
func (r *runtime) groupPosition(path string) (int, int, error) {
	groups, err := r.store.Groups()
	if err != nil {
		return 0, 0, err
	}
	index, count := -1, 0
	for _, group := range groups {
		if group.Archived || parentGroup(group.Name) != parentGroup(path) {
			continue
		}
		if group.Name == path {
			index = count
		}
		count++
	}
	return index, count, nil
}

// FormatReordered is the one line a reorder prints.
func FormatReordered(result Reordered) string {
	return fmt.Sprintf("%s %s now at position %d of %d", result.Kind, result.Target, result.Position, result.Siblings)
}
