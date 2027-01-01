package ui

import (
	"strconv"

	"github.com/YoanWai/agent-manager/internal/keybind"
	"github.com/YoanWai/agent-manager/internal/launch"
	"github.com/YoanWai/agent-manager/internal/sysstat"
	"github.com/YoanWai/agent-manager/internal/ui/composer"
	uiconnections "github.com/YoanWai/agent-manager/internal/ui/connections"
	uilink "github.com/YoanWai/agent-manager/internal/ui/connections/link"
	uieffects "github.com/YoanWai/agent-manager/internal/ui/effects"
	uirail "github.com/YoanWai/agent-manager/internal/ui/rail"
	"github.com/YoanWai/agent-manager/internal/ui/spawn"
	uilaunch "github.com/YoanWai/agent-manager/internal/ui/spawn/launch"
	uisurface "github.com/YoanWai/agent-manager/internal/ui/surface"
	tea "github.com/charmbracelet/bubbletea"
)

// parkedForm is a New Session form off the screen: its spawn is still
// running, or failed while the user was somewhere else.
type parkedForm struct {
	form   *spawn.Surface
	failed bool
}

func (p parkedForm) prompt() *composer.Composer { return p.form.Root().(spawnFormRoot).prompt }

// creatingSession is the row a New Session spawn shows until its session
// exists. host is empty on this machine.
type creatingSession struct {
	host string
	row  uirail.Session
}

func (c creatingSession) selection() uirail.Selection {
	return uirail.Selection{Kind: uirail.SessionRow, SessionID: c.row.ID, Group: c.row.Group, Host: c.host}
}

// remoteCreatingID names the row of a spawn on a connection, whose session
// id only the host can give.
func remoteCreatingID(composerGen int) string { return "creating-" + strconv.Itoa(composerGen) }

// creatingSessions are the New Session spawns queued or running, read from
// the lanes so a row cannot outlive its spawn.
func (m *Model) creatingSessions() []creatingSession {
	var creating []creatingSession
	add := func(host, id, name, prompt, group, tool string) {
		display := name
		if display == "" {
			display = promptPreview(launch.DeliveredPrompt(prompt))
		}
		if display == "" {
			display = namePlaceholder
		}
		creating = append(creating, creatingSession{host: host, row: uirail.Session{
			ID: id, Name: name, DisplayName: display, Tool: tool, Group: group,
			Status: "starting", Pending: "creating", Creating: true,
		}})
	}
	for _, job := range append([]*uieffects.Job{m.effects.Main.Active}, m.effects.Main.Pending...) {
		if job == nil {
			continue
		}
		request, ok := job.Request.(uilaunch.Request)
		if !ok || request.Kind != uilaunch.Form {
			continue
		}
		// A poll can list the session before its spawn reports back.
		if _, listed := m.sessionByID(request.ID); listed {
			continue
		}
		name := request.Name
		if request.AutoNamed {
			name = ""
		}
		add("", request.ID, name, request.Prompt, request.Group, request.ToolName)
	}
	for _, job := range append([]*uieffects.Job{m.effects.Remote.Active}, m.effects.Remote.Pending...) {
		if job == nil {
			continue
		}
		if call := job.Request.(uilink.Call); call.Op == uilink.Spawn && call.FromForm {
			add(call.Host, remoteCreatingID(call.ComposerGen), call.Spawn.Name, call.Spawn.Prompt, *call.Spawn.Group, call.Spawn.Tool)
		}
	}
	return creating
}

// selectedCreating is the selected row when its session is still being
// created.
func (m *Model) selectedCreating() (creatingSession, bool) { return m.creatingAt(m.railSelection()) }

func (m *Model) creatingAt(selection uirail.Selection) (creatingSession, bool) {
	if selection.Kind != uirail.SessionRow {
		return creatingSession{}, false
	}
	for _, creating := range m.creatingSessions() {
		if creating.selection() == selection {
			return creating, true
		}
	}
	return creatingSession{}, false
}

// creatingRefuses is whether an intent needs the session its target row is
// still waiting for.
func (m *Model) creatingRefuses(intent uirail.Intent) bool {
	if _, creating := m.creatingAt(intent.Target); !creating {
		return false
	}
	switch intent.Kind {
	case uirail.Quit, uirail.NewSession, uirail.NewGroup, uirail.NewConnection, uirail.Prompt, uirail.ReviveAll, uirail.KillAll,
		uirail.OpenSettings, uirail.Resize, uirail.OpenMessages, uirail.OpenHelp:
		return false
	}
	return true
}

// parkForm takes the submitted form off the screen and puts the cursor on
// the row of the session it is creating. The spawn owns the images by now.
func (m *Model) parkForm(row uirail.Selection) {
	f := m.form()
	m.surfaces = withoutSurface(m.surfaces, f)
	m.ledger.parked = append(m.ledger.parked, parkedForm{form: f})
	m.rebuildRows()
	m.queueRail(m.rail.Reveal(row).Mutations, 0, true)
	m.workspace.preview = ""
	m.workspace.proc = sysstat.ProcStat{}
	m.workspace.procFor = ""
	m.focus.pane.MovePreview()
}

func withoutSurface(surfaces []uisurface.Surface, gone uisurface.Surface) []uisurface.Surface {
	var kept []uisurface.Surface
	for _, s := range surfaces {
		if s != gone {
			kept = append(kept, s)
		}
	}
	return kept
}

// takeParked hands over the form that submitted composerGen's spawn.
func (m *Model) takeParked(composerGen int) (parkedForm, bool) {
	for i, parked := range m.ledger.parked {
		if parked.prompt().Gen == composerGen {
			m.ledger.parked = append(m.ledger.parked[:i:i], m.ledger.parked[i+1:]...)
			return parked, true
		}
	}
	return parkedForm{}, false
}

// returnForm gives a failed spawn's draft back: on the bare list the form
// reopens, and anywhere else it waits for the next New Session. note says so
// where it waits.
func (m *Model) returnForm(composerGen int, images []composer.Attachment) (note string, cmd tea.Cmd, ok bool) {
	parked, ok := m.takeParked(composerGen)
	if !ok {
		return "", nil, false
	}
	parked.prompt().Attachments = images
	if m.listClear() && m.quick() == nil && !m.rail.Busy() {
		return "", m.showForm(parked.form), true
	}
	parked.failed = true
	m.ledger.parked = append(m.ledger.parked, parked)
	return m.listKeyHint(keybind.NewSession, " - %s reopens the draft"), nil, true
}

// reopenFailedForm shows the oldest draft a failed spawn left waiting.
func (m *Model) reopenFailedForm() (tea.Cmd, bool) {
	for _, parked := range m.ledger.parked {
		if parked.failed {
			m.takeParked(parked.prompt().Gen)
			m.closeQuick()
			m.clearErr()
			return m.showForm(parked.form), true
		}
	}
	return nil, false
}

// showForm puts a parked form back up. Reads it asked for while it was away
// were dropped, so it asks again, and it takes a CLI's answer that came in.
func (m *Model) showForm(f *spawn.Surface) tea.Cmd {
	m.push(f)
	m.fitChoices()
	m.syncFormFieldWidths()
	m.forgetWorktreeCapability()
	if !f.Remote.On() {
		f.Env().SetProfiles(m.workspace.envProfiles)
	}
	return tea.Batch(m.formWorktreeProbeCmd(false), m.savedForFormCmd())
}

// settleRemoteForm settles the form a finished spawn on a connection came
// from, and moves the cursor from the placeholder to the session.
func (m *Model) settleRemoteForm(call uilink.Call, result uilink.Result, err error) (note string, cmd tea.Cmd) {
	if err != nil {
		note, cmd, _ = m.returnForm(call.ComposerGen, nil)
		return note, cmd
	}
	m.takeParked(call.ComposerGen)
	sess := result.Session
	m.ssh.Arrived(call.Host, uiconnections.Session{
		ID: sess.ID, Name: sess.Name, Tool: sess.Tool, Directory: sess.Directory, Group: sess.Group,
		Status: sess.Status, Archived: sess.Archived, Branch: sess.Branch, AgentSessionID: sess.AgentSessionID,
	})
	placeholder := uirail.Selection{Kind: uirail.SessionRow, SessionID: remoteCreatingID(call.ComposerGen), Group: *call.Spawn.Group, Host: call.Host}
	created := uirail.Selection{Kind: uirail.SessionRow, SessionID: sess.ID, Group: sess.Group, Host: call.Host}
	selected := m.railSelection() == placeholder
	m.rebuildRows()
	if !selected {
		return "", nil
	}
	if !m.rail.Focus(created) {
		// The placeholder was kept in a filtered list by its selection alone.
		m.rail.ClearStatusFilter()
		if !m.rail.Focus(created) {
			return "", nil
		}
	}
	if q := m.quick(); q != nil && railSelection(q.Aim) == placeholder {
		q.Aim = quickAim(created)
	}
	return "", m.syncRemotePreview()
}
