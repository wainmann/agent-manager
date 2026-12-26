package hermes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/YoanWai/agent-manager/internal/agentsession"
	"github.com/YoanWai/agent-manager/internal/conversation"
	"github.com/YoanWai/agent-manager/internal/sqliteuri"
)

var profilePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func stateDB(env agentsession.Env, profile string) string {
	root := strings.TrimSpace(env.Get("HERMES_HOME"))
	if root != "" {
		root = filepath.Clean(root)
	}
	if root != "" && filepath.Base(filepath.Dir(root)) == "profiles" {
		if profile == "" {
			return filepath.Join(root, "state.db")
		}
		root = filepath.Dir(filepath.Dir(root))
	}
	if root == "" {
		home, err := defaultHome(env)
		if err != nil {
			return ""
		}
		root = home
	}
	if profile == "" {
		if data, err := os.ReadFile(filepath.Join(root, "active_profile")); err == nil {
			profile = strings.TrimSpace(string(data))
		}
	}
	if profile != "" && profile != "default" && profilePattern.MatchString(profile) {
		return filepath.Join(root, "profiles", profile, "state.db")
	}
	return filepath.Join(root, "state.db")
}

// capture finds the CLI conversation Hermes created after first input.
// Hermes records exact cwd and Unix creation time in state.db, which
// distinguishes parallel sessions in the same project.
func capture(path, cwd string, launchedAt time.Time, claimed map[string]bool) (string, bool) {
	db, err := sqliteuri.OpenReadOnly(path)
	if err != nil {
		return "", false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `
		SELECT id, cwd, started_at
		FROM sessions
		WHERE source = 'cli' AND started_at >= ?
		ORDER BY started_at ASC
		LIMIT 200`, float64(launchedAt.UnixNano())/float64(time.Second))
	if err != nil {
		return "", false
	}
	defer rows.Close()
	wantCwd := agentsession.ResolvePath(cwd)
	var cands []agentsession.Candidate
	for rows.Next() {
		var id string
		var sessionCwd sql.NullString
		var started float64
		if rows.Scan(&id, &sessionCwd, &started) != nil {
			return "", false
		}
		if !agentsession.ValidSessionID(id) || claimed[id] || !sessionCwd.Valid || agentsession.ResolvePath(sessionCwd.String) != wantCwd {
			continue
		}
		cands = append(cands, agentsession.Candidate{ID: id, ModTime: time.Unix(0, int64(started*float64(time.Second)))})
	}
	if rows.Err() != nil {
		return "", false
	}
	return agentsession.Earliest(cands)
}

// activitySQL is the freshest activity hermes itself computes: the
// mid-turn heartbeat and the newest message timestamp, either lagging the
// other, floored by the session start. A resumed conversation's first turn
// pushes one of the first two.
const activitySQL = `MAX(
	COALESCE(s.last_activity_at, s.started_at),
	COALESCE((SELECT MAX(m.timestamp) FROM messages m WHERE m.session_id = s.id), s.started_at),
	s.started_at
)`

func queryActivity(ctx context.Context, db *sql.DB, add func(id string, sessionCwd sql.NullString, activity float64)) error {
	rows, err := db.QueryContext(ctx, `
		SELECT s.id, s.cwd, `+activitySQL+`
		FROM sessions s
		WHERE s.source = 'cli'`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var sessionCwd sql.NullString
		var activity float64
		if err := rows.Scan(&id, &sessionCwd, &activity); err != nil {
			return err
		}
		add(id, sessionCwd, activity)
	}
	return rows.Err()
}

func snapshot(path, cwd string) (map[string]int64, error) {
	db, err := sqliteuri.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wantCwd := agentsession.ResolvePath(cwd)
	snapshot := map[string]int64{storeKey + path: 0}
	err = queryActivity(ctx, db, func(id string, sessionCwd sql.NullString, activity float64) {
		if !agentsession.ValidSessionID(id) || !sessionCwd.Valid || agentsession.ResolvePath(sessionCwd.String) != wantCwd {
			return
		}
		snapshot[id] = int64(activity * float64(time.Second))
	})
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

// storeKey prefixes the snapshot entry naming the state.db it was taken from.
// A conversation id never holds ":", so it cannot collide.
const storeKey = "store:"

// snapshotFits reports whether snapshot was taken from path. Against another
// state.db every conversation would look new. An older release named no store
// and read the one hermes resolves without a profile, so such a snapshot fits
// only a session without one.
func snapshotFits(snapshot map[string]int64, path, profile string) bool {
	if _, ok := snapshot[storeKey+path]; ok {
		return true
	}
	for key := range snapshot {
		if strings.HasPrefix(key, storeKey) {
			return false
		}
	}
	return profile == ""
}

// recapture admits the cwd's conversations whose activity columns outran the
// snapshot: the resumed session is the one that turned again.
func recapture(path, cwd string, snapshot map[string]int64, claimed map[string]bool) (string, bool) {
	db, err := sqliteuri.OpenReadOnly(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wantCwd := agentsession.ResolvePath(cwd)
	var cands []agentsession.Candidate
	err = queryActivity(ctx, db, func(id string, sessionCwd sql.NullString, activity float64) {
		if !agentsession.ValidSessionID(id) || claimed[id] || !sessionCwd.Valid || agentsession.ResolvePath(sessionCwd.String) != wantCwd {
			return
		}
		activityNs := int64(activity * float64(time.Second))
		if !agentsession.AfterSnapshot(snapshot, id, activityNs) {
			return
		}
		cands = append(cands, agentsession.Candidate{ID: id, ModTime: time.Unix(0, activityNs)})
	})
	if err != nil || len(cands) != 1 {
		return "", false
	}
	return cands[0].ID, true
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// terminalConversation reads the conversation Hermes last wrote for a terminal.
// Hermes writes it on startup and on /new, and again as it closes, which
// covers /branch and /resume unless it is killed outright. Only a crumb
// written for the session's directory between since and until counts, where
// a zero until sets no bound: a pane started after the session's died can be
// handed the same terminal.
func terminalConversation(tty string, since, until time.Time, cwd string) (string, error) {
	home := os.Getenv("HERMES_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(userHome, ".hermes")
	}
	name := unsafeName.ReplaceAllString(strings.Trim(strings.TrimSpace(tty), "/"), "-")
	if name == "" || !strings.HasPrefix(tty, "/dev/") {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(home, "terminal-sessions", "tty-"+name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var crumb struct {
		SessionID string  `json:"session_id"`
		Cwd       string  `json:"cwd"`
		Written   float64 `json:"ts"`
	}
	if json.Unmarshal(data, &crumb) != nil || crumb.Written < unixSeconds(since) || !sameDir(crumb.Cwd, cwd) {
		return "", nil
	}
	if !until.IsZero() && crumb.Written > unixSeconds(until) {
		return "", nil
	}
	return crumb.SessionID, nil
}

func sameDir(a, b string) bool {
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && resolvedA == resolvedB
}

func unixSeconds(at time.Time) float64 {
	return float64(at.UnixNano()) / 1e9
}

// store reads the database Hermes keeps its sessions in, one per profile.
type store struct{}

func (store) Capture(launch agentsession.Launch, launchedAt time.Time, claimed map[string]bool, _ string) (string, bool) {
	return capture(stateDB(launch.Env, launch.Profile), launch.Cwd, launchedAt, claimed)
}

func (store) Snapshot(launch agentsession.Launch) (map[string]int64, error) {
	return snapshot(stateDB(launch.Env, launch.Profile), launch.Cwd)
}

func (store) Recapture(launch agentsession.Launch, snapshot map[string]int64, claimed map[string]bool) (string, bool) {
	path := stateDB(launch.Env, launch.Profile)
	if !snapshotFits(snapshot, path, launch.Profile) {
		return "", false
	}
	return recapture(path, launch.Cwd, snapshot, claimed)
}

func closing(agent conversation.Agent, since, until time.Time, cwd string) (string, error) {
	return terminalConversation(agent.TTY, since, until, cwd)
}
