<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/wordmark-dark.svg">
    <img src="docs/brand/wordmark-light.svg" alt="agent-manager" width="340">
  </picture>
</h1>

<p align="center"><b>The fastest developer workflow for every AI coding agent.</b></p>

<p align="center">agent manager is a local terminal app that connects to your existing subscriptions and tools.</p>

<p align="center">
  English · <a href="README.zh-CN.md">简体中文</a> · <a href="README.ja.md">日本語</a>
</p>

<p align="center">
  <a href="https://peerlist.io/yoanwai/project/agent-manager" target="_blank" rel="noopener noreferrer">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="docs/brand/peerlist-laurel-dark.webp">
      <img src="docs/brand/peerlist-laurel-light.webp" alt="Live on Peerlist Launchpad" width="331" height="90">
    </picture>
  </a>
</p>

<p align="center">
  <a href="https://trendshift.io/repositories/89312?utm_source=trendshift-badge&amp;utm_medium=badge&amp;utm_campaign=badge-trendshift-89312" target="_blank" rel="noopener noreferrer"><img src="https://trendshift.io/api/badge/trendshift/repositories/89312/daily?language=Go" alt="agent-manager on Trendshift" width="250" height="55"></a>
  <a href="https://www.producthunt.com/products/agent-manager?utm_source=badge-featured&amp;utm_medium=badge" target="_blank" rel="noopener noreferrer"><img src="https://api.producthunt.com/widgets/embed-image/v1/featured.svg?post_id=1212310&amp;theme=dark" alt="agent-manager on Product Hunt" width="250" height="54"></a>
</p>

<p align="center">
  <a href="https://github.com/wainmann/agent-manager/stargazers"><img src="https://img.shields.io/github/stars/wainmann/agent-manager?style=for-the-badge&label=stars&labelColor=1f2328&color=96591f" alt="stars"></a>
  <a href="https://github.com/wainmann/agent-manager/releases"><img src="https://img.shields.io/github/downloads/wainmann/agent-manager/total?style=for-the-badge&label=downloads&labelColor=1f2328&color=6f42c1" alt="downloads"></a>
  <a href="https://github.com/wainmann/agent-manager/releases/latest"><img src="https://img.shields.io/github/v/release/wainmann/agent-manager?style=for-the-badge&label=release&labelColor=1f2328&color=2f5f8f" alt="latest release"></a>
  <a href="https://discord.gg/ecS88An7pF"><img src="https://img.shields.io/badge/discord-join-5865F2?style=for-the-badge&logo=discord&logoColor=white&labelColor=1f2328" alt="Discord"></a>
  <a href="https://github.com/sponsors/YoanWai"><img src="https://img.shields.io/badge/sponsor-github-bf4b78?style=for-the-badge&logo=githubsponsors&logoColor=white&labelColor=1f2328" alt="Sponsor on GitHub"></a>
  <br>
  <a href="https://github.com/wainmann/agent-manager/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/wainmann/agent-manager/ci.yml?branch=main&style=for-the-badge&label=build&labelColor=1f2328&color=2f7f62" alt="CI status"></a>
  <a href="https://app.codecov.io/gh/wainmann/agent-manager"><img src="https://img.shields.io/codecov/c/github/wainmann/agent-manager?branch=main&style=for-the-badge&label=coverage&labelColor=1f2328" alt="test coverage"></a>
  <a href="https://pkg.go.dev/github.com/YoanWai/agent-manager"><img src="https://img.shields.io/badge/go.dev-reference-007d9c?style=for-the-badge&logo=go&logoColor=white" alt="Go package reference"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/wainmann/agent-manager?style=for-the-badge&label=license&labelColor=1f2328&color=59636e" alt="licence"></a>
</p>

![three agents spawned from the quick prompt bar, one each on Claude Code, Codex and Gemini CLI, tab picking the CLI each time, each new agent landing in the list](docs/demo.gif)

Claude Code, Codex, OpenCode, Grok, Gemini CLI, Antigravity CLI, Pi, Command Code, Hermes Agent, Muse Code, Oh My Pi, Cursor CLI, Kiro CLI, and GitHub Copilot CLI run side by side. Each tool runs in its own persistent tmux session.

agent-manager is a thin layer over the CLIs you already have. Each session launches your own installed tool as-is: your login, your subscription, your config files, your MCP servers, and every feature the tool ships all carry over, exactly as they behave in a plain terminal.

Instead of hunting through terminal tabs to see which agent is done and which is stuck, every session shows up in one list with live status, grouped into a project tree you can fold and reorder. You answer any of them without attaching: `space` sends a prompt straight into a session's pane, or spawns a new agent in the selected group. A dead session revives on its own conversation with `v`. And `ctrl+r` opens a full-file diff of what an agent changed, syntax-highlighted, where the comments you leave on lines go back to the agent's pane as one review prompt when you press `C`.

Press `f` on a session to continue its conversation in a separate named fork.

The mouse works across the whole manager. The wheel moves the cursor, a click on a session focuses it, and a click on its row or the mouse back button brings you back. Drag a row by its handle (`⠿` in Advanced, `=` in Compatible) to reorder it or move it into another group, and the `[…]` at the end of every row opens its actions. The divider between the list and the preview drags, and while any message is left, a click on `messages` in the key legend opens it. In a focused pane a drag selects and copies text, and a click on a link opens it in your browser. Settings has a mouse toggle for terminals where you want native selection back. Settings → **symbols** switches between **Advanced** geometric marks (the default) and **Compatible** ASCII marks, with a live preview.

![Mouse demo with the geometric marks used by Advanced mode: the wheel moves the cursor, clicks focus and leave sessions, the ⠿ handle drags rows, and […] opens row actions](docs/demo-mouse.gif)

The tools you use alongside agents live in the same list: `T` opens a shell under the selected agent, or in the selected group, for builds, Git, and one-off commands. An agent can spawn another, send it a message, and wait until it is done: every MCP-capable session carries those tools on launch.

Save named instructions in Settings and reuse them from the New Session form, the quick prompt, a focused session, `spawn --saved`, `send --saved`, or `create_session`. See [Saved prompts](docs/usage.md#saved-prompts).

Not here yet: cost tracking.

**Jump to:** [Install](#install) · [Usage](#usage) · [Keys](docs/usage.md#keys) · [Diff review](docs/usage.md#diff-review) · [Configuration](docs/configuration.md) · [Docs site](https://agent-manager.dev/docs/)

## Supported tools

Status detection supports **Claude Code**, **OpenCode**, **Codex**, **Grok Build**, **Gemini CLI**, **Antigravity CLI**, **Pi**, **Command Code**, **Hermes Agent**, **Muse Code**, **Oh My Pi**, **Cursor CLI**, **Kiro CLI**, and **GitHub Copilot CLI**. Each one's launch, revive, fork, and status rules ship in the binary (Hermes, Antigravity, Oh My Pi, Cursor CLI, Kiro CLI, and GitHub Copilot CLI have no fork), so an upgrade brings the current version of all of them (see [Configuration](docs/configuration.md#agent-clis)). A CLI that is not on the list is a [feature request](https://github.com/wainmann/agent-manager/issues/new/choose).

## Install

Runs on macOS, Linux, Windows (with [psmux](docs/install.md#windows)) and WSL2.

```bash
brew install agent-manager                         # Homebrew (macOS / Linux)
brew install --cask yoanwai/tap/agent-manager      # Homebrew cask, prebuilt binary
yay -S agent-manager-bin                           # Arch Linux (AUR)
mise use -g github:wainmann/agent-manager          # mise
go install github.com/YoanWai/agent-manager@latest # Go
```

```bash
# install script (macOS / Linux / WSL2)
curl -fsSL https://github.com/wainmann/agent-manager/releases/latest/download/install.sh | sh
```

```powershell
# install script (Windows)
irm https://github.com/wainmann/agent-manager/releases/latest/download/install.ps1 | iex
```

```powershell
# Scoop (Windows)
scoop bucket add yoanwai https://github.com/YoanWai/scoop-bucket
scoop install yoanwai/agent-manager
```

Prebuilt binaries for every platform are on [Releases](https://github.com/wainmann/agent-manager/releases). [docs/install.md](docs/install.md) covers dependencies, checking a download, updating and uninstalling.

## Usage

Run `agent-manager` to open your session list. Sessions keep running when you
quit the manager. From the list, press `?` and then `tab` for the task guide,
or click **Guide** in the Help footer. The guide shows your current bindings.
The steps below use the defaults.

### Sessions

- **Spawn an agent on a task.** Press `n`, choose a CLI and directory, and give it a starting prompt. To start in a group's default directory, select the group and send a task with `space` then `enter`. See [Quick prompt mode](docs/usage.md#quick-prompt-mode).
- **Give an agent its own worktree.** Turn on **worktree** in the new-session form, or press `ctrl+t` before sending a quick prompt to a group. See [Worktree sessions](docs/usage.md#worktree-sessions).
- **Open a shell under an agent.** Press `T` on a local agent row to open a shell under it in its working directory. On an SSH row, the shell opens on that host as a separate row in the selected group, using the group's default directory or the remote login directory. See [Terminal tabs](docs/usage.md#terminal-tabs).
- **Free RAM and come back later.** Press `x` to kill a session, then `v` to revive it. When the conversation ID is known, revive resumes that conversation. On a local agent row, use `f` to continue in a second session when the CLI supports forking. See [Killing and reviving sessions](docs/usage.md#killing-and-reviving-sessions).
- **Give the sessions more room.** Set **sessions layout** in Settings (`s`) to **full screen**. See [Full-screen sessions](docs/usage.md#full-screen-sessions).

### Prompt

Press `w` to find sessions that need attention. Select an agent, press
`space`, type a reply and press `enter`. Use text only on SSH rows. On a
local agent row, paste an image with `ctrl+v`, or press `y` to open Copy
and then `y` for the newest reply. See [Quick prompt mode](docs/usage.md#quick-prompt-mode).

### Review

Select a local agent row and press `ctrl+r` to read its diff in whole-file
context. Select a line, press `c`, type your comment and press `enter` to
save it. Press `C`, then `enter` or `y` to send the drafts as one review
round. See [Diff review](docs/usage.md#diff-review).

### MCP

Ask an agent to start another Agent Manager session on a specific task.
Agents with MCP can call `create_session`. Agents using the shell can run
`agent-manager spawn`. See [Spawning and steering other agents](docs/usage.md#spawning-and-steering-other-agents).

### Keys

Open `?` for the live key map and press `/` to search it. Open Settings
(`s`) and choose **keybindings** to remap list and session controls. A
session's `[…]` menu shows its available actions and keys. See the
[default keys](docs/usage.md#keys) and [configuration](docs/configuration.md).

| Default key | Action |
|-------------|--------|
| `n` / `g` | New session / new group |
| `enter` / `A` | Focus in place / attach full screen |
| `ctrl+q` or `ctrl+\` | Return from inside a session |
| `space` / `w` | Quick prompt / attention filter |
| `T` / `f` | New terminal tab / fork a local conversation |
| `x` / `v` / `R` | Kill / revive / restart with an empty context |
| `ctrl+r` | Review the selected local session's diff |
| `o` / `F3` | Open the working directory in your editor from the list / from inside a session |
| `?` then `tab` | Switch from the list's key map to the task guide |

![the session tree, with a Claude Code session's latest answer in the preview](docs/screenshot-sessions.png)

## Development

```bash
go run .
mkdir -p /tmp/amtest && env -u TMUX TMUX_TMPDIR=/tmp/amtest SHELL=/bin/sh go test -race ./...   # end-to-end tests drive a real tmux server
```

See [CONTRIBUTING.md](.github/CONTRIBUTING.md) for the checks CI runs, and [AGENTS.md](AGENTS.md) if you point a coding agent at this repo.

## Community

Join the [Agent Manager Community](https://discord.gg/ecS88An7pF) on Discord. Ask questions and get setup help in #help, share your setup in #workflows, and talk about contributing in #dev. Bugs and feature requests go in [GitHub issues](https://github.com/wainmann/agent-manager/issues/new/choose).

## Contributing

**Contributors and collaborators wanted.** agent-manager is actively looking for people to help build it. Unassigned issues are free to take, comment on one to claim it, and regular contributors get invited as collaborators. Say hi in #dev on [Discord](https://discord.gg/ecS88An7pF).

Bug reports, feature ideas, and pull requests are welcome. See [CONTRIBUTING.md](.github/CONTRIBUTING.md) for setup and the checks CI runs. Project roles and how decisions are made are in [GOVERNANCE.md](GOVERNANCE.md), with the current roster in [MAINTAINERS.md](MAINTAINERS.md). Questions and setups worth sharing go in [Discussions](https://github.com/wainmann/agent-manager/discussions). Security reports go through a [private advisory](https://github.com/wainmann/agent-manager/security/advisories/new); see [SECURITY.md](.github/SECURITY.md).

### Contributors

<a href="https://github.com/wainmann/agent-manager/graphs/contributors"><img src="https://raw.githubusercontent.com/wainmann/agent-manager/badges/contributors.png" alt="Contributors"></a>

## Sponsors

<p align="center">
  <a href="https://github.com/dempc6469">
    <img src="https://github.com/dempc6469.png?size=144" width="72" height="72" alt="dempc6469">
    <br>
    <sub><b>@dempc6469</b></sub>
  </a>
</p>

<p align="center">
  <a href="https://github.com/sponsors/YoanWai"><img src="https://img.shields.io/badge/Sponsor_this_project-bf4b78?style=for-the-badge&logo=githubsponsors&logoColor=white&labelColor=1f2328" alt="Sponsor this project" height="28"></a>
</p>

<p align="center"><sub>Sponsored by</sub></p>

<p align="center">
  <a href="https://www.jetbrains.com/community/opensource/"><picture><source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/JetBrains/logos/master/web/jetbrains/jetbrains-white.svg"><img src="https://resources.jetbrains.com/storage/products/company/brand/logos/jetbrains.svg" alt="JetBrains logo" height="28"></picture></a>
  &nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;
  <a href="https://sentry.io"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/sponsors/sentry-dark.svg"><img src="docs/brand/sponsors/sentry-light.svg" alt="Sentry logo" height="28"></picture></a>
  &nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;
  <a href="https://signpath.io"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/sponsors/signpath-dark.svg"><img src="docs/brand/sponsors/signpath-light.svg" alt="SignPath logo" height="28"></picture></a>
</p>

## Code signing policy

See the [Code signing policy](docs/code-signing.md) for signing scope, team roles, and privacy.
Crash reports are off by default. [Opt in through Settings or the shell](docs/configuration.md#crash-reports).

## License

[Apache-2.0](LICENSE)

---

<p align="center">
  <a href="https://peerlist.io/yoanwai/project/agent-manager" target="_blank" rel="noopener noreferrer"><img src="https://peerlist.io/api/v1/projects/embed/PRJHLKLOOER7EER9D1L6RPED7N8M8J?showUpvote=false&amp;theme=dark" alt="agent-manager on Peerlist Launchpad" width="184" height="54"></a>
  <a href="https://www.producthunt.com/products/agent-manager?utm_source=badge-review&amp;utm_medium=badge" target="_blank" rel="noopener noreferrer"><img src="https://api.producthunt.com/widgets/embed-image/v1/review.svg?post_id=1212310&amp;theme=dark" alt="Review agent-manager on Product Hunt" width="250" height="54"></a>
</p>
