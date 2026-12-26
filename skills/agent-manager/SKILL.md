---
name: agent-manager
description: Run a fleet of AI coding agents as live tmux sessions with agent-manager. Use when a developer is running more than one coding agent, needs to see which one is working or blocked, wants to spawn, message, wait on or read a sibling agent working in its own git worktree, or wants to review an agent's diff without leaving the terminal.
license: Apache-2.0
homepage: https://agent-manager.dev
repository: https://github.com/wainmann/agent-manager
---

<!--
Why this skill exists: it packages the operating procedure for agent-manager (spawn,
status, answer-without-attaching, diff review) so an AI agent can install the knowledge
once instead of re-deriving it from the docs on every session. The site serves this file,
digest-sealed, at https://agent-manager.dev/skills/agent-manager/SKILL.md; the copy in
this repository is what makes it installable through skills.sh.
-->

# Run a fleet of coding agents with agent-manager

agent-manager is a single Go binary on top of tmux. Every row in its list is a real tmux
session running a real coding CLI: the developer's own installation, login, config and MCP
servers. It never wraps or re-implements an agent; it reads the same pane a human would and
colours the row by what that pane is doing.

## When to use this

- The developer is running more than one coding agent and cannot tell which is blocked.
- They want to spawn an agent on an independent task without losing the one already running.
- They want an agent's conversation to survive a crash, a reboot, or a closed terminal.
- They want to review a diff and send line comments back into the agent's prompt.

Do not reach for it to *replace* a coding CLI. It starts the CLIs that are already installed.

## Install

macOS, Linux and Windows, amd64 and arm64. Needs git and tmux 3.1+, or psmux 3.4.0+ on
Windows. It also runs inside WSL2.

```bash
brew install agent-manager
```

Other routes: the install script, the AUR (`yay -S agent-manager-bin`), `mise use -g
github:wainmann/agent-manager`, `go install github.com/YoanWai/agent-manager@latest`, or a
prebuilt binary from the releases page.

## The keys that matter

| Key | What it does |
| --- | --- |
| `space` | Opens quick prompt mode, a prompt bar docked in the footer. On a group row it spawns a new agent with that prompt; on a session row it answers the agent already running there. |
| `tab` / `alt+m` | Cycles which CLI the next spawn starts. |
| `shift+tab` | Steps the CLI back one. |
| `ctrl+l` / `ctrl+x` / `ctrl+y` | Picks the spawn's model, reasoning effort and profile from the ones the CLI reports. |
| `ctrl+g` | Steps the environment profile the spawn launches under, starting from the target group's. |
| `ctrl+t` / `alt+w` | Toggles spawning the agent into a fresh git worktree and branch. |
| `ctrl+r` | Opens a full-screen whole-file diff whose line comments go back to the agent as one review prompt. |
| `v` | Revives a dead session on the conversation it held. |
| `y` | Opens the copy menu on the selected session, without attaching. A second key copies one value to the system clipboard: `y` the newest reply (so `yy` copies it), `n` the name, `i` the session id, `d` the directory, `b` the worktree branch, `c` the CLI's conversation id. |

## Status colours

A row is coloured `working`, `waiting`, `finished`, `idle` or `errored`. Claude Code
reports through hook events; every other CLI is read from its pane with regexes. Fourteen
CLIs ship with working profiles: Claude Code, OpenCode, Codex, Grok Build, Gemini CLI,
Antigravity CLI, Pi, Command Code, Hermes Agent, Muse Code, Oh My Pi, Cursor CLI, Kiro CLI and GitHub Copilot CLI. Every profile
ships in the binary, so an upgrade brings the current rules for all of them. A CLI
outside that list is a feature request, and the `CLIs` row in Settings > Sessions ends with
`request CLI support`, which opens one prefilled.

## Working with sibling agents

Run these from a shell inside a managed session. Work with other agents only when the user
asks for it, or when the **coordination** row in Settings allows it. Every session spends the
user's tokens, so start one per workstream.

```bash
agent-manager sessions --json
agent-manager spawn --tool codex --name api-login-fix --worktree \
  --prompt "Fix the token expiry check in the login API, add a test, and commit."
agent-manager wait <session-id> --timeout 5m
agent-manager read <session-id>
agent-manager send <session-id> "Cover the expired token case too."
```

1. **Look first.** `sessions` lists every agent with its id, CLI, directory and status. Reuse
   an idle one that already knows the work.
2. **Spawn.** The new agent cannot see this conversation, so `--prompt` states the whole
   task. `--worktree` gives it its own checkout and branch. `--tool` defaults to the
   caller's CLI. The output carries the session id the other commands take.
3. **Wait.** `wait` returns when the agent stops working or needs an answer. The default
   timeout is 50s and the maximum is 5m. It exits non-zero on a timeout, so run it again
   while the agent is still working.
4. **Read.** `read` prints the agent's current screen: its answer, or the question it is
   waiting on.
5. **Send.** `send` queues a follow-up and types it in once the agent is at rest, so it never
   answers an approval prompt. `message-status <message-id>` tells you whether it landed.
   Delivery and status updates need the manager running.
6. **Review.** Take the agent's `directory` from `sessions --json` and read its diff there with
   git. To show the user a diff, run `review-repo <path>` and `review-mode branch` from your
   own session, and `ctrl+r` on your row opens it.
7. **Clean up.** Once the work is saved, `delete <session-id>` removes the session with its
   worktree and branch. A worktree with uncommitted or unpushed work, or one another session
   still uses, stays with its branch, and the notice says so.

For work split across several agents, `task create`, `task claim` and `task finish` keep a
shared list, and `reserve <path>` declares the files you are about to edit in a shared
checkout. `agent-manager --help` lists every command.

Sessions of MCP-capable CLIs also carry these as MCP tools: `list_sessions`,
`create_session`, `wait_for_session`, `read_session`, `send_session`, `message_status`,
`review`, `delete_session`, `task` and `reserve_files`.

## Reference

- Documentation: https://agent-manager.dev/docs/
- Every page as Markdown: https://agent-manager.dev/llms.txt
- Reference API: https://agent-manager.dev/openapi.json
- Documentation MCP server: https://agent-manager.dev/mcp
