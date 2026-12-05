# Usage

How to run tern-multica once it is installed (installation is covered in the project README).

- [Running it](#running-it)
- [Signing in](#signing-in)
  - [Without a browser: SSH, containers, other machines](#without-a-browser-ssh-containers-other-machines)
  - [Choosing the workspace](#choosing-the-workspace)
  - [Where the sign-in is kept, and signing out](#where-the-sign-in-is-kept-and-signing-out)
  - [Other ways to sign in](#other-ways-to-sign-in)
- [Tokens: `mul_` and `mat_`](#tokens-mul_-and-mat_)
- [Flags and environment](#flags-and-environment)
- [Modes by pane width](#modes-by-pane-width)
- [Keys](#keys)
- [Pinning a ticket to a pane](#pinning-a-ticket-to-a-pane)
- [Run confirmation](#run-confirmation)
- [Plain mode](#plain-mode)
- [Doctor](#doctor)
- [Trying it without an account](#trying-it-without-an-account)
- [Troubleshooting](#troubleshooting)

## Running it

tern-multica draws its UI through Tern's TSP protocol, so it runs inside a Tern pane, typically next to
your coding agent:

```sh
tern split @focused right -- tern-multica   # a column beside the agent
tern split @focused down -- tern-multica    # a strip under the agent
tern-multica                                # in a pane or window of its own
```

It talks to the Multica HTTP API only. It does not read or control your agent, its files or its runs.

```text
tern-multica [flags]          run inside a Tern pane
tern-multica login [flags]    sign in with your browser (or --token) and choose a workspace
tern-multica logout           remove the saved sign-in from this machine
tern-multica doctor [flags]   check the setup (prints and exits)
tern-multica version          print the version (also --version)
tern-multica --plain          print one plain-text page and exit
tern-multica --help           sign-in order, modes, keys and every flag
```

## Signing in

Sign in with your browser, the way `multica login` does:

```sh
tern-multica login
```

It opens Multica's sign-in page in your browser. Once you sign in there, the web app hands the browser
session back to tern-multica on this machine (a one-off listener on `127.0.0.1`), which exchanges it at
once for a personal access token named `tern-multica (<hostname>)`, valid for 90 days, checks it with the
server and saves it. The browser session itself is never stored or printed. It then lists your
workspaces: one is taken by itself, several are a numbered question, none means creating one first in
the web app (`<app>/workspaces/new`). The sign-in waits 5 minutes for the browser; `ctrl+c` cancels.

Started without a sign-in (or with a token the server rejects, say an expired one), the app itself opens
on the same page in its pane: **Sign in with browser** (selected; `enter`), **Paste a token**, and the
other ways below. While it waits for the browser it shows the link (click it, or **Copy** it), **Open
again**, a countdown and **Cancel** (`esc`). After the workspace choice the app opens in the same pane;
there is nothing to restart.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/signin-waiting-dark.webp">
  <img src="images/signin-waiting-light.webp" width="480" alt="Waiting for the browser: the sign-in link with Copy and Open again, a countdown and Cancel">
</picture>

| `login` flag | Meaning |
| --- | --- |
| `--server-url URL` | the Multica API (default: `MULTICA_SERVER_URL`, the saved sign-in's, the multica CLI's, else `https://api.multica.ai`) |
| `--app-url URL` | the Multica web app, where you sign in (default: `MULTICA_APP_URL` or `FRONTEND_ORIGIN`, the saved sign-in's, the multica CLI's `app_url`, `https://multica.ai` for Multica Cloud; otherwise you are asked, with the server URL suggested) |
| `--no-browser` | do not open a browser; print the link only |
| `--callback-host HOST` | where the browser sends the sign-in back: `localhost` (default), `127.0.0.1`, or an RFC 1918 IPv4 address of this machine |
| `--token [mul_…]` | sign in with a personal access token instead of the browser; without a value it asks for it, hidden |
| `--workspace-slug SLUG`, `--workspace-id UUID` | use this workspace instead of asking |
| `--profile NAME` | read the server and app URL from this multica CLI profile |

The app takes `--app-url` and `--callback-host` too, for the in-pane sign-in.

### Without a browser: SSH, containers, other machines

The link always appears (in the pane and in `login`'s output), so you can open it in any browser. The
browser then has to reach this machine's callback port:

- **Over SSH**, tern-multica notices the session and prints the port forward to run in a terminal on your
  own computer before opening the link: `ssh -L <port>:127.0.0.1:<port> <user>@<remote-host>`.
- **A browser elsewhere on your LAN** can call back to this machine's LAN address with
  `--callback-host 192.168.1.20` (this machine's RFC 1918 IPv4 address; hostnames are refused). The
  web app accepts that only when a self-hosted server sets `ALLOW_PRIVATE_CLI_CALLBACK=true`, and
  tern-multica warns about it. When the web app itself is on a private address, tern-multica picks the
  callback host the same way the multica CLI does.
- `$BROWSER` is honoured when set (`%s` stands for the link); on Linux without a display no browser is
  started.

No way to reach the machine at all? Use **Paste a token** or `tern-multica login --token`.

### Choosing the workspace

After signing in, tern-multica lists your workspaces (`GET /api/workspaces`). One is picked by itself,
several are a choice (`j`/`k` and `enter` or a click in the pane, a number in `login`), and with none it
points you to the web app to create one. The choice is saved with the sign-in; `--workspace-slug` or
`--workspace-id` skip the question, and `tern-multica login` again changes it. When a token comes from
elsewhere (the environment, say) but no workspace is set, the pane asks the same question and saves only
the workspace.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/signin-workspace-dark.webp">
  <img src="images/signin-workspace-light.webp" width="480" alt="Choose a workspace: Northwind, Northwind Design and Northwind Ops, the first one selected">
</picture>

### Where the sign-in is kept, and signing out

`tern-multica login` writes its own file, never the multica CLI's: `$XDG_CONFIG_HOME/tern-multica/login.json`
(`~/.config/tern-multica/login.json` by default; on Windows `%AppData%\tern-multica\login.json`). The
directory is `0700` and the file `0600`, written atomically. It holds the server and web app URLs, the
workspace, the token, and your name and email for display.

The saved token is only ever sent to the server it was saved for: when `--server-url` or
`MULTICA_SERVER_URL` names another server, the whole saved sign-in is ignored (and `doctor` says so).

`tern-multica logout` deletes the file. The token stays valid until it expires (90 days after sign-in)
or you revoke it in Multica under **Settings → API tokens**, as with the multica CLI. If a token is
still set in the environment or the multica CLI config, logout says that tern-multica keeps using it.

### Other ways to sign in

Each setting is taken from the first source that has it:

1. **Flags:** `--server-url`, `--token`, `--workspace-id` or `--workspace-slug` (`--app-url` for sign-in).
2. **Environment:** `MULTICA_SERVER_URL`, `MULTICA_TOKEN`, `MULTICA_WORKSPACE_ID` or
   `MULTICA_WORKSPACE_SLUG` (`MULTICA_APP_URL` or `FRONTEND_ORIGIN` for sign-in).
3. **The saved sign-in** from `tern-multica login`, for its own server only.
4. **The multica CLI's config**, read only: `~/.multica/config.json` as written by `multica login`
   (keys `server_url`, `app_url`, `token`, `workspace_id`). `--profile NAME` or `MULTICA_PROFILE`
   selects `~/.multica/profiles/NAME/config.json`. Inside an agent run managed by the Multica daemon,
   `$MULTICA_TASK_CONFIG_ROOT/config.json` is tried first.
5. The server defaults to `https://api.multica.ai` (web app `https://multica.ai`).

With a personal access token from **Settings → API tokens** (it starts with `mul_`):

```sh
tern-multica login --token                       # asks for it, hidden, checks it and saves it
# or, without saving anything:
export MULTICA_TOKEN=mul_xxxxxxxx
export MULTICA_WORKSPACE_SLUG=northwind          # or MULTICA_WORKSPACE_ID=<uuid>
export MULTICA_SERVER_URL=https://multica.example.com   # only when self-hosted
tern-multica doctor
```

If you already use the multica CLI, its config is read when nothing else is set. Prefer `login`, the
environment or the CLI config over `--token` on the app's command line, which can end up in your shell
history. Outside Tern, the app prints these steps and exits with code 2.

## Tokens: `mul_` and `mat_`

| Token | Where it comes from | What you get |
| --- | --- | --- |
| `mul_…` personal access token | `tern-multica login` (browser sign-in, 90 days) or Settings → API tokens | everything your workspace role allows, live updates over the websocket |
| `mat_…` agent task token | set as `MULTICA_TOKEN` by the Multica daemon inside an agent's run | issues, board, projects, autopilots and the rest, acting as that agent; see below |

With a `mat_` token:

- the **Inbox** and **Chat** show a card explaining that they need a personal token: the server keeps
  them for people and refuses an agent;
- saved views and Multica pins usually look empty (an agent has none of its own);
- writes are attributed to the agent;
- the websocket refuses the token, so the app **polls every 15 s**. Give it a personal token for the
  socket only with `--realtime-token mul_…` or `MULTICA_REALTIME_TOKEN`. A `mul_` token for the same
  workspace in your saved sign-in (same server only) or in the multica CLI config is used for the socket
  automatically.

The token is never printed or logged; `doctor` reports only its kind. See
[API coverage](api-coverage.md#authentication-and-tokens) for the server-side rules.

## Flags and environment

| Flag | Environment | Default | Meaning |
| --- | --- | --- | --- |
| `--server-url` | `MULTICA_SERVER_URL` | `https://api.multica.ai` | Multica API base URL |
| `--app-url` | `MULTICA_APP_URL`, `FRONTEND_ORIGIN` | `https://multica.ai` for Multica Cloud | Multica web app, for the browser sign-in |
| `--callback-host` | | `localhost` | where the browser sends the in-pane sign-in back ([Signing in](#without-a-browser-ssh-containers-other-machines)) |
| `--token` | `MULTICA_TOKEN` | | personal access token (or agent task token) |
| `--workspace-id` | `MULTICA_WORKSPACE_ID` | | workspace UUID |
| `--workspace-slug` | `MULTICA_WORKSPACE_SLUG` | | workspace slug, e.g. `northwind` |
| `--profile` | `MULTICA_PROFILE` | | multica CLI profile to read credentials from |
| `--realtime-token` | `MULTICA_REALTIME_TOKEN` | | personal token used only for the websocket |
| `--source` | | `live` | `live`, or `fixture:<dir>` to replay a fixture offline |
| `--mode` | | `auto` | `auto` (by pane width), `compact`, `companion` or `management` |
| `--shell` | | `adaptive` | layout family: `adaptive`, `mail` or `tabs` ([Layouts](layouts.md#forcing-a-mode-or-a-shell)) |
| `--view` | | | start on a view: `home`, `window`, `list`, `board`, `gantt`, `frontier`, `mine`, `inbox`, `projects`, `views`, `chat`, `autopilots`, `agents` |
| `--issue` | | | open this issue (`NW-42`), in `--view` or in Issues with the issue selected |
| `--pin` | | | pin this issue to the pane on start |
| `--window` | | the pane's identity | key under which the pane's pin is stored |
| `--plain` | | | print plain text once and exit |
| `--debug` | | | show the measured pane size and density |
| `--version` | | | print the version and exit |

Other environment the app reads: `XDG_CONFIG_HOME` (where `tern-multica login` saves), `XDG_STATE_HOME`
(where pins are stored), `BROWSER` (the browser for sign-in), `VISUAL` / `EDITOR` (for editing
descriptions in your editor).

## Modes by pane width

| Pane width | Mode | Layout |
| --- | --- | --- |
| < 70 columns | compact | one view at a time, a segmented switcher, the pinned ticket as a pill |
| 70–129 columns | companion | pill navigation, a pinned-ticket bar, the view below |
| ≥ 130 columns | management | folders, list and reading pane, like a mail client |

Resizing the pane switches mode live and keeps your place. `--mode` forces one. Details and per-mode
keys: [Layouts](layouts.md).

## Keys

The key legend at the bottom of the pane always shows the keys that work right now; `?` shows more where
the legend is shortened. Mouse and trackpad work too: click to select, click again or double-click to
open.

**Everywhere**

| Key | Does |
| --- | --- |
| `q`, `ctrl+c`, `ctrl+d` | quit (`q` only when nothing is being typed) |
| `esc` | close the current sheet, picker or drawer; after a jump from Home, back to Home |
| `[` `]` | previous / next view (management: folder) |
| `1`–`9`, `0` | jump to a view (compact, companion) or folder (management, when the folders have focus) |
| `tab` `⇧tab` | next / previous view (companion) or pane (management) |

**Per view** (the most used keys; each view's full table is in [Views](views.md))

| View | Keys |
| --- | --- |
| [Home](views.md#home) | `hjkl` move between tiles and rows, `enter` open, `p` pin a ticket |
| [This window](views.md#this-window) | `p` pin by number or identifier, `⇧P` pick from a list, `n`/`p` next/previous issue, `u` unpin |
| [Issues, My issues](views.md#issues-and-my-issues) | `j`/`k` move, `enter` open, `/` search, `f` filter, `o` display, `x` select, `s` `p` `a` `l` `m` `d` status, priority, assignee, labels, project, dates, `c` new issue, `b` pin to this pane |
| [Views](views.md#views-directory) | `enter` open, `s` star, `t` next tab |
| [Board](views.md#board) | `hjkl` move, `enter` peek, `⇧H`/`⇧L` move the card a column, `m` move mode, `n` new issue, `s` swimlanes |
| [Gantt](views.md#gantt) | `j`/`k` issue, `h`/`l` pan, `z` zoom, `t` today, `p` project |
| [Frontier](views.md#frontier) | `hjkl` move, `m`/`e`/`r` map / epics / ready now, `s`/`d` start / done, `c` critical step |
| [Inbox](views.md#inbox) | `j`/`k` move, `e` archive, `h` snooze, `u` read/unread, `z` undo, `t` next tab |
| [Projects](views.md#projects) | `enter` open, `n` new, `/` search, `⇧O` open its issues |
| [Chat](views.md#chat) | `enter` open, `i` write, `n` new chat, `p` pin, `x` archive |
| [Autopilots](views.md#autopilots) | `enter` open, `r` run now, `e` pause/activate, `t` add trigger |
| [Agents](views.md#agents) | `a`/`s`/`r` agents / squads / runtimes, `enter` open |
| [Issue panel](views.md#issue-panel-and-create-form) | `s` `a` `p` `P` `l` status, assignee, priority, project, labels, `d` due date, `t` title, `D` description, `c` comment, `e` every field |

## Pinning a ticket to a pane

Each Tern pane can have one **pinned ticket**, the issue you are working on there. It is always on screen
(a pill, a bar or a card, depending on the mode) and has its own view, **This window**.

- Pin with `p` and a number (`42`) or an identifier (`NW-42`), `⇧P` to pick from your issues, the pin
  actions in Home, Issues and the issue panel, or `--pin NW-42` on start.
- `u` in This window unpins.
- The pin is **local**: it is stored per workspace and per pane under
  `$XDG_STATE_HOME/tern-multica/pins/` (default `~/.local/state/tern-multica/pins/`) and is never sent to
  Multica. The pane is identified by `tern whoami --json` (session and pane), or by `--window KEY`; a
  pane that cannot be identified uses `default`. Restarting the app in the same pane keeps the pin; a new
  pane starts unpinned. With a fixture source, pins live in memory only.
- This is separate from Multica's own sidebar pins (issues, projects and views), which the
  [Views directory](views.md#views-directory) manages.

## Run confirmation

tern-multica never starts, stops, cancels or reruns agent runs on its own, and asks before any change that
would make Multica start one:

- assigning an agent or squad to an issue outside Backlog;
- moving an agent-owned issue out of Backlog to a status that is not done or cancelled (including board
  moves, where the web app does not ask);
- posting a comment that would trigger an agent (Multica's trigger preview decides; `/note` comments never
  trigger);
- running a quick action, running an autopilot now, or activating a paused autopilot.

The dialog offers to apply the change and start the run, to apply it without starting ("Don't start
yet", sent as `suppress_run`), or to cancel. Creating an issue with an agent assignee offers to create it
in Backlog instead. See [API coverage](api-coverage.md#conservative-behaviour).

## Plain mode

`--plain` renders the start view once as plain text, 100 columns wide, to standard output and exits. The
same happens automatically when TSP is not available (not a Tern pane), so `tern-multica --plain | less`
or a quick look over SSH works anywhere the credentials do.

## Doctor

`tern-multica doctor` checks the setup and prints one line per check, never the token:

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

The `login` line says where the credential comes from (your saved sign-in, the environment, the `--token`
flag or the multica CLI config) and its kind, and warns when a saved sign-in is skipped because another
server was asked for. Then it checks where the server URL and token came from, whether TSP is
available, whether the server answers (`GET /api/me`), the workspace, inbox and chat access, and the
websocket handshake. Exit codes: `0` the app can work (warnings allowed), `1` a required check failed,
`2` configuration is missing (the failing line says to run `tern-multica login`).

## Trying it without an account

From a checkout of the source, replay the bundled demo workspace (Northwind, with made-up issues,
people and agents):

```sh
go run ./cmd/tern-multica --source fixture:fixtures/demo
```

A **Demo data** badge marks the data source. Everything works, including writes, which are applied in
memory and forgotten on exit. See [Architecture](architecture.md#fixtures-and-the-replay-seam).

## Troubleshooting

| Symptom | What to do |
| --- | --- |
| The pane shows **Sign in to Multica** | not signed in, no workspace chosen, or the saved token expired (the page says which); choose **Sign in with browser**, see [Signing in](#signing-in) |
| It prints text and exits | TSP is not available: you are not in a Tern pane, or inside tmux, screen or zellij without TSP pass-through. `doctor` says which; sign in with `tern-multica login` from any shell |
| The browser says the callback address is not allowed | the callback host is not loopback; use the SSH port forward, or set `ALLOW_PRIVATE_CLI_CALLBACK=true` on a self-hosted server for `--callback-host <LAN IP>`; see [Signing in](#signing-in) |
| The saved sign-in is not used | `MULTICA_SERVER_URL` or `--server-url` names another server than the one you signed in to; `doctor` says so |
| "Multica rejected the token" | the token is wrong, expired or revoked; run `tern-multica login` |
| "Workspace not available" | the workspace id or slug is wrong, or the token's user is not a member |
| Inbox or Chat says it needs a personal token | you are running with an agent task token (`mat_`); see [Tokens](#tokens-mul_-and-mat_) |
| The dot says `Polling` | the websocket is not available (agent token, or refused); data still refreshes every 15 s. See [Realtime](realtime.md) |
| The dot says `Reconnecting` | the websocket dropped; it retries with backoff and refetches everything once it is back |
| "Multica is rate limiting requests" | the app waits for the server's `Retry-After` and retries by itself |
| The layout is not the one you want | force it with `--mode compact\|companion\|management` |
| The pin is gone after reopening | pins belong to the pane; a new pane starts unpinned. Use `--window KEY` for a stable key |
| Anything else | run `tern-multica doctor`; for a view-level bug, a view that crashes shows a "This view hit a bug" card and logs a stack trace to stderr |
