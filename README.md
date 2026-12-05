# tern-multica

**Your [Multica](https://multica.ai) workspace in a [Tern](https://github.com/stencil-hq/tern-sdk) pane, right next to your coding agent.**

[![CI](https://github.com/theblazehen/tern-multica/actions/workflows/ci.yml/badge.svg)](https://github.com/theblazehen/tern-multica/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/theblazehen/tern-multica?sort=semver)](https://github.com/theblazehen/tern-multica/releases/latest) [![Go version](https://img.shields.io/github/go-mod/go-version/theblazehen/tern-multica)](go.mod) [![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)

tern-multica is a native client for the Multica issue tracker: issues, board, inbox, chat with your
agents, autopilots and more, drawn by Tern through its Surface Protocol (TSP). It looks like the Multica
web app, works from the keyboard, and reshapes itself to fit whatever pane you give it.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/management-issues-dark.webp">
  <img src="docs/images/management-issues-light.webp" alt="tern-multica in management mode: folders on the left, the issue list in the middle with NW-42 'Ship the v2 onboarding flow' selected, and its details in the reading pane">
</picture>

<sub>Every screenshot shows the bundled demo workspace, Northwind: made-up people, agents and issues.</sub>

## Contents

- [Why](#why)
- [Features](#features)
- [Gallery](#gallery)
- [Three layouts, one app](#three-layouts-one-app)
- [Quick start](#quick-start)
- [Keys](#keys)
- [Pinning a ticket to a pane](#pinning-a-ticket-to-a-pane)
- [Agent runs never start by surprise](#agent-runs-never-start-by-surprise)
- [Troubleshooting](#troubleshooting)
- [Limitations](#limitations)
- [Documentation](#documentation)
- [Development](#development)
- [License and acknowledgements](#license-and-acknowledgements)

## Why

- **It sits beside your coding agent.** Split a Tern pane, and the ticket you are working on stays in
  view while the agent works on it: pinned to the pane, with its status, sub-issues, pull requests and
  latest run.
- **Keyboard first.** `j`/`k`, `enter`, `esc`, single-letter actions, and a key legend at the bottom that
  always shows what works right now. The mouse works too.
- **Native and light.** A single Go binary; Tern draws the UI natively, so there is no browser engine and
  memory use stays in the tens of megabytes.
- **API only.** It talks to the Multica HTTP API and its websocket, nothing else. It never reads or
  controls your agent, its files or its runs.
- **Faithful to the web app.** The same palette, status glyphs, page headers and views as Multica on the
  web, so nothing needs relearning.

## Features

- **Issues:** the web app's list with grouping, ordering, every filter dimension (plus an advanced filter
  tree), saved views, batch edits, search, CSV export and a create form with duplicate detection.
- **Board:** status columns, swimlanes by parent, project or assignee, move mode, and a peek drawer.
- **Issue panel:** one detail view everywhere: properties, sub-issues, relations, pull requests,
  attachments, agent runs and their transcripts (read-only), comments with mentions, and editing in your
  `$EDITOR`.
- **Planning:** a **Gantt** chart per project and **Frontier**, which lays out sub-issues and blockers by
  depth, shows what is ready now and highlights the critical path.
- **Projects:** list, overview with a progress chart and per-assignee breakdown, and each project's issues.
- **Talk:** the **Inbox** with snooze, archive and undo, and **Chat** with your agents, replies streaming in.
- **Automate:** **Autopilots** with triggers, run history, run now and pause; **Agents**, squads and
  runtimes.
- **Home:** a start page with your open work, what needs you, what is in progress, unread inbox and chat.
- **Live updates** over the websocket, with reconnects and a polling fallback.
- **Plain mode:** outside Tern (or with `--plain`) it prints one plain-text page and exits.

Each view and its keys are described in [docs/views.md](docs/views.md).

## Gallery

<table>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.webp">
        <img src="docs/images/home-light.webp" alt="Home: counters, the pinned ticket, work that needs you, work in progress, inbox, chat and autopilots">
      </picture>
      <br><b>Home</b>: the start page, with the pinned ticket and what needs you.
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.webp">
        <img src="docs/images/board-light.webp" alt="Board with Backlog, Todo, In Progress and In Review columns, agents working on cards">
      </picture>
      <br><b>Board</b>: columns by status, live agent timers, swimlanes and a peek drawer.
    </td>
  </tr>
  <tr>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/inbox-dark.webp">
        <img src="docs/images/inbox-light.webp" alt="Inbox: notifications with the selected issue open in the reading pane">
      </picture>
      <br><b>Inbox</b>: notifications, snooze, archive and undo.
    </td>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/chat-dark.webp">
        <img src="docs/images/chat-light.webp" alt="Chat with the agent Atlas about the v2 onboarding launch">
      </picture>
      <br><b>Chat</b>: talk to your agents, with their tool steps.
    </td>
  </tr>
  <tr>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/gantt-dark.webp">
        <img src="docs/images/gantt-light.webp" alt="Gantt chart of the Website relaunch project, grouped by parent issue">
      </picture>
      <br><b>Gantt</b>: a project's schedule, grouped by parent.
    </td>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/frontier-dark.webp">
        <img src="docs/images/frontier-light.webp" alt="Frontier: counters, the critical path, and issues in columns by blocker depth">
      </picture>
      <br><b>Frontier</b>: what is ready, running or waiting, and the critical path.
    </td>
  </tr>
  <tr>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/projects-dark.webp">
        <img src="docs/images/projects-light.webp" alt="The Website relaunch project: progress, a progress chart, description and work by assignee">
      </picture>
      <br><b>Projects</b>: progress over time and who is doing what.
    </td>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/autopilots-dark.webp">
        <img src="docs/images/autopilots-light.webp" alt="The Nightly dependency check autopilot: runbook, schedule trigger and run history">
      </picture>
      <br><b>Autopilots</b>: runbook, triggers and run history.
    </td>
  </tr>
  <tr>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/filters-dark.webp">
        <img src="docs/images/filters-light.webp" alt="The filter sheet over the issue list, choosing statuses with issue counts">
      </picture>
      <br><b>Filters</b>: every dimension the web app has, with counts.
    </td>
    <td>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/run-confirm-dark.webp">
        <img src="docs/images/run-confirm-light.webp" alt="Dialog 'Start an agent run?' with Apply and start, Apply, don't start, and Cancel">
      </picture>
      <br><b>Run confirmation</b>: asks before anything would start an agent.
    </td>
  </tr>
</table>

A quick tour: pin a ticket to the pane, switch to the board, peek at a card, open the pinned ticket.

<img src="docs/images/tour.webp" alt="Animated tour: pinning NW-42 from the issue list, switching to the board, peeking at a card and opening This window" width="800">

## Three layouts, one app

The pane's width picks the layout, and resizing switches it live without losing your place: the view, the
selection, open filters and the pinned ticket stay put. `--mode` forces one.

<table>
  <tr>
    <td width="33%" valign="top">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/compact-dark.webp">
        <img src="docs/images/compact-light.webp" alt="Compact: a coding agent on the left, tern-multica in a narrow column on the right showing the pinned ticket">
      </picture>
    </td>
    <td width="33%" valign="top">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/companion-dark.webp">
        <img src="docs/images/companion-light.webp" alt="Companion: navigation pills, the pinned-ticket bar, the issue list and the selected issue below it">
      </picture>
    </td>
    <td width="33%" valign="top">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/strip-dark.webp">
        <img src="docs/images/strip-light.webp" alt="Companion as a strip under the coding agent, showing the pinned ticket">
      </picture>
    </td>
  </tr>
  <tr>
    <td valign="top"><b>Compact</b>, under 70 columns: a ~430 px column beside the agent. One view at a time, a segmented switcher, the pinned ticket as a pill.</td>
    <td valign="top"><b>Companion</b>, 70–129 columns: a ~865 px window. Navigation pills, a pinned-ticket bar, the list with the selected issue below.</td>
    <td valign="top"><b>Companion</b> also fits a strip under the agent.</td>
  </tr>
</table>

**Management**, 130 columns and up (a laptop screen or a monitor), works like a mail client: folders, the
folder's list, and the selected issue in a reading pane, as in the screenshot at the top.
[Here it is on a 2560 × 1440 monitor](docs/images/management-wide-dark.webp).

[docs/layouts.md](docs/layouts.md) covers each mode and its keys.

## Quick start

### Requirements

- **[Tern](https://github.com/stencil-hq/tern-sdk)**, the terminal that draws native UI for programs
  in its panes. Outside Tern (or in tmux, screen or zellij without TSP pass-through), tern-multica prints
  a plain-text page and exits.
- A **Multica** account and workspace, on Multica Cloud or self-hosted. Not needed for the demo.

### Install

**Release binaries.** Download the archive for your system (Linux and macOS on amd64 and arm64, Windows
on amd64) from [GitHub Releases](https://github.com/theblazehen/tern-multica/releases), check it against
`SHA256SUMS`, unpack it and put `tern-multica` on your `PATH`.

**With Go** (the minimum version is in [`go.mod`](go.mod)):

```sh
go install github.com/theblazehen/tern-multica/cmd/tern-multica@latest
```

**From source:**

```sh
git clone https://github.com/theblazehen/tern-multica
cd tern-multica
go build -o bin/ ./cmd/tern-multica     # or: mise run build
```

### Sign in

Sign in with your browser, the same way `multica login` does:

```sh
tern-multica login
```

Multica opens in your browser; once you sign in there, tern-multica saves a personal access token and
asks which workspace to show (one workspace is picked by itself). Or just start `tern-multica` in a pane:
signed out, it opens on a **Sign in with browser** page and continues straight into your workspace.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/signin-dark.webp">
  <img src="docs/images/signin-light.webp" width="480" alt="The sign-in page in a pane: Sign in with browser (selected) and Paste a token, with the other ways to sign in below">
</picture>

- **No browser here** (SSH, a container)? The page and `tern-multica login --no-browser` show the link to
  open on any computer. Over SSH they also print the port forward to run first:
  `ssh -L <port>:127.0.0.1:<port> <user>@<remote-host>`. A browser on another machine of your LAN can
  call back to `--callback-host <this machine's LAN IP>` when the server sets
  `ALLOW_PRIVATE_CLI_CALLBACK=true`.
- **Self-hosted?** Pass `--server-url https://multica.example.com` (or set `MULTICA_SERVER_URL`).
  tern-multica asks where the web app is when it can't tell (`--app-url` or `MULTICA_APP_URL` skip
  the question); on Multica Cloud it knows.
- **Workspace:** `--workspace-slug northwind` skips the question; run `tern-multica login` again to switch.
- **Where it is kept:** `~/.config/tern-multica/login.json` (`$XDG_CONFIG_HOME`; on Windows your user
  config folder), readable by you only. It is used only with the server it was saved for. The multica
  CLI's own config is never touched.
- **Lifetime:** the token lasts 90 days, like the multica CLI's. `tern-multica logout` deletes it from
  this machine; revoke it in Multica under **Settings → API tokens**.

#### Other ways to sign in

For each setting tern-multica uses the first of: flags (`--server-url`, `--token`, `--workspace-id` or
`--workspace-slug`), the environment (`MULTICA_SERVER_URL`, `MULTICA_TOKEN`, `MULTICA_WORKSPACE_ID` or
`MULTICA_WORKSPACE_SLUG`), the saved sign-in, then the multica CLI's config (`~/.multica/config.json`
after `multica login`, read only; `--profile NAME` picks a profile). So:

```sh
tern-multica login --token                                    # paste a token from Settings → API tokens
export MULTICA_TOKEN=mul_xxxxxxxx MULTICA_WORKSPACE_SLUG=northwind   # or the environment
tern-multica doctor                                           # check the setup
```

**Personal token (`mul_…`) or agent token (`mat_…`)?** Use a personal token. An agent task token (the one
the Multica daemon sets as `MULTICA_TOKEN` inside an agent's run) works for issues, the board, projects,
autopilots and the rest, acting as that agent, but:

- **Inbox** and **Chat** are unavailable: the server keeps them for people;
- saved views and Multica's sidebar pins usually look empty, since an agent has none of its own;
- writes are attributed to the agent;
- the websocket refuses the token, so the app polls every 15 s. `--realtime-token mul_…` (or
  `MULTICA_REALTIME_TOKEN`) gives it a personal token for the socket alone; a saved sign-in for the same
  server and workspace is used for that automatically.

### Run it in a pane

In a Tern window, split the focused pane (say, your agent's) and run tern-multica in the new one:

```sh
tern split @focused right -- tern-multica    # a column beside the agent
tern split @focused down -- tern-multica     # a strip under the agent
```

Or just run `tern-multica` in a pane or window of its own. `tern-multica --help` lists every flag;
`--view board` starts on a view and `--pin NW-42` pins a ticket.

### Try the demo

No account needed. From a checkout of this repository (the fixture path is relative to it):

```sh
go run ./cmd/tern-multica --source fixture:fixtures/demo     # or: mise run demo
```

It replays Northwind, the made-up workspace from the screenshots, with a **Demo data** badge on screen.
Everything works, writes included: they are kept in memory and forgotten on exit.

## Keys

The legend at the bottom of the pane always shows the keys that work right now; `?` shows more where it is
shortened. Click to select, click again or double-click to open.

| Key | Does |
| --- | --- |
| `j` / `k`, arrows | move |
| `enter` | open |
| `esc` | close a sheet, picker or drawer; back to Home after a jump from Home |
| `[` / `]` | previous / next view (management: folder) |
| `1`–`9`, `0` | jump to a view (compact, companion) or a folder (management, folders focused) |
| `tab` / `⇧tab` | next / previous view (companion) or pane (management) |
| `/` | search |
| `f` / `o` | filters / display options (Issues, Board) |
| `c` (Issues), `n` (Board) | new issue |
| `s` `p` `a` `l` | status, priority, assignee, labels of the selected issue (Issues) |
| `b` (Issues), `p` (This window) | pin a ticket to this pane |
| `q`, `ctrl+c` | quit (`q` only when nothing is being typed) |

The full tables, per view, are in [docs/usage.md](docs/usage.md#keys) and [docs/views.md](docs/views.md).

## Pinning a ticket to a pane

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/issue-detail-dark.webp">
  <img src="docs/images/issue-detail-light.webp" align="right" width="300" alt="This window: the pinned ticket NW-42 as a card with sub-issues, latest comment, pull request and latest run, above the full issue panel">
</picture>

Each Tern pane can have one **pinned ticket**: the issue you are working on there. It is always on screen
(a pill, a bar or a card, depending on the layout) and has its own view, **This window**, with its card
and the full issue panel.

- Pin with `p` and a number (`42`) or identifier (`NW-42`) in This window, `⇧P` to pick from your issues,
  `b` in Issues, or `--pin NW-42` on start. `u` unpins.
- Pins are **local**: stored per workspace and per pane under `~/.local/state/tern-multica/pins/`
  (`$XDG_STATE_HOME`), never sent to Multica. Restarting the app in the same pane keeps its pin;
  `--window KEY` gives a pane a stable key of your choosing.

<br clear="right">

## Agent runs never start by surprise

tern-multica never starts, stops, cancels or reruns an agent run on its own, and it asks first whenever a
change would make Multica start one:

- assigning an agent or squad to an issue outside Backlog;
- moving an agent-owned issue out of Backlog (board moves included, where the web app does not ask);
- posting a comment that would trigger an agent (`/note` comments never do);
- running a quick action or an autopilot now, or turning a paused autopilot back on.

The dialog offers **Apply and start**, **Apply, don't start** (the change without the run) and
**Cancel**. Creating an issue for an agent offers to create it in Backlog instead.

## Troubleshooting

Start with `tern-multica doctor`. It checks where the sign-in comes from (the saved sign-in, the
environment, a flag or the multica CLI config) and the token's kind, the server, Tern, reachability, the
workspace, inbox and chat access, and the websocket, one line each, without ever printing the token:

```text
tern-multica doctor
  [ok  ] login         personal access token from tern-multica login (~/.config/tern-multica/login.json), saved 2026-12-05; browser sign-ins last 90 days
  [ok  ] server        https://api.multica.ai (from your saved sign-in)
  [ok  ] token         personal access token (mul_) (from your saved sign-in)
  [ok  ] tern          TSP available: …
  [ok  ] reachability  answered in 84ms
  [ok  ] signed in as  Maya Chen
  [ok  ] workspace     Northwind (…, prefix NW) (from your saved sign-in)
  [ok  ] inbox/chat    available
  [ok  ] realtime      websocket connected and authenticated
```

| Symptom | What to do |
| --- | --- |
| **Sign in to Multica** page | not signed in, or the token expired: choose **Sign in with browser**; see [Sign in](#sign-in) |
| It prints text and exits | not in a Tern pane (run `tern-multica login` first), or in a multiplexer without TSP pass-through |
| "Multica rejected the token" | the token is wrong, expired or revoked; run `tern-multica login` |
| The saved sign-in is not used | `MULTICA_SERVER_URL` or `--server-url` names another server; `doctor` says so |
| Inbox or Chat needs a personal token | you are using an agent token (`mat_`) |
| The status dot says `Polling` | no websocket (agent token, or refused); data still refreshes every 15 s |
| Wrong layout | force one with `--mode compact`, `companion` or `management` |

More in [docs/usage.md](docs/usage.md#troubleshooting).

## Limitations

- **Runs are read-only.** You can see agent runs and their transcripts but not stop, cancel, rerun or
  steer them. That is deliberate.
- **Agent tokens (`mat_`)** lose the inbox, chat, saved views and realtime updates, as described in
  [Sign in](#sign-in).
- **Writes are tested against fakes.** Read endpoints have been checked against a running Multica server;
  writes are covered by tests against local test servers and the fixture replay. A server version with
  different write semantics may behave differently, so please report anything that looks off.
- **Mostly tested in headless Tern.** Layouts and screenshots are checked in Tern's headless renderer;
  if something looks different in your Tern window, please open an issue.
- No file uploads, no adding emoji reactions, and no workspace, member or agent management. The full
  list of gaps is in [docs/api-coverage.md](docs/api-coverage.md#known-gaps).

This is a community project, not an official Multica client.

## Documentation

- [Usage](docs/usage.md): signing in, tokens, flags and environment, keys, pins, run confirmation, plain
  mode, `doctor`, troubleshooting.
- [Views](docs/views.md): every view with its actions and keys.
- [Layouts](docs/layouts.md): the compact, companion and management modes.
- [Architecture](docs/architecture.md): packages, data flow, optimistic writes, fixtures.
- [API coverage](docs/api-coverage.md): the Multica endpoints used, parity with the web app, known gaps.
- [Realtime](docs/realtime.md): the websocket, reconnects and the polling fallback.
- [Styling](docs/styling.md): how the web app's look is rebuilt with Tern stylesheets.
- [Testing](docs/testing.md): the checks, the fake server and known limitations.

## Development

You need Go and, ideally, [mise](https://mise.jdx.dev), which installs the pinned tools and runs the tasks
in [`mise.toml`](mise.toml):

```sh
mise install            # Go, golangci-lint and the other pinned tools
mise run demo           # the app on the demo workspace
mise run test           # unit tests with the race detector (no Tern or network needed)
mise run ci             # fmt check, vet, lint, tidy and tests, as in CI
mise run gen-demo       # regenerate fixtures/demo from tools/gendemo
mise run screenshots    # reshoot these screenshots from the demo (needs Tern, uv and ImageMagick)
```

Without mise, the plain `go` commands in `mise.toml` work just as well. The screenshot tooling is described
in [tools/screenshots](tools/screenshots/README.md), and the demo workspace in
[fixtures/README.md](fixtures/README.md).

Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md) and the
[code of conduct](CODE_OF_CONDUCT.md). Report security issues as described in [SECURITY.md](SECURITY.md).
Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License and acknowledgements

tern-multica is licensed under the [GNU General Public License v3.0](LICENSE).

Thanks to [Multica](https://multica.ai), whose web app this follows closely and whose API makes it
possible, and to [Tern](https://github.com/stencil-hq/tern-sdk) and its SDK, which do all the drawing.
