package rail

// ListedAgents is the local agents in the order the list draws them, folded
// groups included, so an agent is found whether its group is open or not.
// Shells are left out.
func (m Model) ListedAgents() []Session {
	var agents []Session
	for _, session := range m.listedSessions() {
		if !session.IsShell {
			agents = append(agents, session)
		}
	}
	return agents
}
