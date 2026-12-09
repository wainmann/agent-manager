package lifecyclehook

import (
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/update"
)

// The two events that belong to the manager, not to a session.
const (
	EventUpdateAvailable = "update_available"
	EventUpgraded        = "upgraded"
)

// Settings that remember what the update events already reported. They are
// separate from last_seen_version, which the greeting advances.
const (
	upgradedVersionKey = "hook_upgraded_version"
	updateNotifiedKey  = "hook_update_notified"
)

// AnnounceUpgrade emits upgraded when this manager starts on a newer build
// than the last one that recorded itself. The first start only records the
// version, and a dev build records nothing. A compare-and-swap on the stored
// version lets one of several starting managers report it.
func AnnounceUpgrade(st *store.Store, events Emitter, current string) error {
	if !update.IsRelease(current) {
		return nil
	}
	previous, err := st.Setting(upgradedVersionKey)
	if err != nil || previous == current {
		return err
	}
	won, err := st.SwapSetting(upgradedVersionKey, previous, current)
	if err != nil || !won || !isUpgrade(previous, current) {
		return err
	}
	events.Emit(Event{Name: EventUpgraded, Update: &UpdateInfo{Current: current, Previous: previous}})
	return nil
}

// isUpgrade is true for a newer stable build or a move between channels or
// nightlies. A downgrade only moves the stored version.
func isUpgrade(previous, current string) bool {
	if !update.IsRelease(previous) {
		return false
	}
	if update.IsNightly(previous) || update.IsNightly(current) {
		return true
	}
	return update.Newer(current, previous)
}

// AnnounceUpdateAvailable emits update_available once for each latest
// version a successful release check finds. The stored marker keeps a
// second check, or a second manager, from reporting the same version.
func AnnounceUpdateAvailable(st *store.Store, events Emitter, current, latest, url string) error {
	if latest == "" {
		return nil
	}
	notified, err := st.Setting(updateNotifiedKey)
	if err != nil || notified == latest {
		return err
	}
	won, err := st.SwapSetting(updateNotifiedKey, notified, latest)
	if err != nil || !won {
		return err
	}
	events.Emit(Event{Name: EventUpdateAvailable, Update: &UpdateInfo{Current: current, Latest: latest, URL: url}})
	return nil
}
