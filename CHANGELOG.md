# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0] - 2026-12-05

Sign in with your browser.

### Added

- **`tern-multica login`** signs in with your browser, the same way `multica login` does: the web app
  hands the browser session to a one-off listener on this machine, which exchanges it for a personal
  access token (`tern-multica (<hostname>)`, valid 90 days) and never stores the session itself. One
  workspace is picked by itself, several are a question, none points to the web app.
  `--no-browser` prints the link only; over SSH it prints the `ssh -L` port forward; `--callback-host`
  sends the sign-in to this machine's LAN address when the server allows it; `--token` signs in with a
  pasted personal access token (asked for without echo, checked before it is saved);
  `--workspace-slug` / `--workspace-id` skip the workspace question; `--app-url` names a self-hosted
  web app (asked for when it cannot be known).
- **In-pane sign-in.** Started signed out, the app opens on a page with **Sign in with browser**
  (selected) and **Paste a token**: it shows the link to click or copy, a countdown, the SSH hint, then
  the workspace picker, and continues straight into the workspace in the same pane. An expired or
  revoked token, or a token without a workspace, lands there too, with the reason.
- **`tern-multica logout`** removes the saved sign-in.
- **`doctor`** has a `login` line: where the credential comes from (the saved sign-in, the
  environment, a flag or the multica CLI config) and its kind, never the token.
- `tools/fakeserver` plays the web app's part of the browser sign-in (`/login`, `POST /api/tokens`)
  and can list several workspaces (`-workspaces`), for tests and screenshots.

### Changed

- The sign-in is saved in tern-multica's own file, `$XDG_CONFIG_HOME/tern-multica/login.json`
  (`0600`), and fills each setting after flags and the environment, before the multica CLI config,
  which is still read and never written. The saved token is only ever used with the server it was
  saved for.
- The `--help` text, the plain-text sign-in steps, the README and the docs lead with
  `tern-multica login`; "Multica rejected the token" now says to run it.

## [0.1.0] - 2026-12-05

First public release: a Tern-native companion client for the [Multica](https://multica.ai) project
tracker. It talks to the Multica HTTP API (and its realtime socket) only and draws its UI inside a
Tern pane, next to your coding agent.

### Added

- **Adaptive layout** that follows the pane width: *compact* (< 70 columns, a narrow column beside
  the agent), *companion* (70-129 columns, tabs plus a pinned-ticket bar) and *management*
  (130+ columns, folders | list | reading pane, like a mail client). `--mode` forces one; light and
  dark themes follow Tern and are styled after the Multica web app.
- **Views**: Home (start page with live tiles), This window (the ticket pinned to this Tern pane),
  Issues list and My issues (scopes, built-in and saved views, filters, grouping, batch actions,
  pins), Board (kanban with group-by, swimlanes, moves with the web app's handoff and run
  confirmations, time-in-column ages and live agent spinners), Gantt (project timeline with
  day/week/month zoom), Frontier (what can start now, what it
  unblocks, the critical path), Inbox, Projects, Views, Chat with agents, Autopilots and Agents
  (read-only presence, squads and runtimes).
- **Issue detail and editing** shared by every view: all fields with their editors, the description
  (editable in the app or in `$EDITOR`), threaded comments with @mentions, activity, sub-issues,
  relations, pull requests, attachments and a read-only run list with a transcript viewer; a
  create-issue form; global search (`/`) with an identifier fast path.
- **Pin a ticket to a window** (`p`, or `--pin NW-42`) so the pane beside an agent always shows the
  work it is doing; `--issue` and `--view` choose where to start.
- **Live updates** over Multica's realtime socket, with automatic fallback to polling when the token
  cannot use it; optimistic writes that roll back on error; views never block on the network and
  show loading, empty and error states.
- **Sign-in discovery** from flags, `MULTICA_*` environment variables or the `multica` CLI config
  (including named profiles). Personal access tokens (`mul_…`) unlock everything; agent task tokens
  (`mat_…`) work for issues, and the views the server keeps for people say so.
- **`tern-multica doctor`** checks the server, the token kind (never the token itself), the
  workspace, realtime and the Tern connection; a sign-in page explains what to do when no
  credentials are found.
- **`--plain`** prints one plain-text page and exits; this is also what happens outside Tern.
- **`--source fixture:<dir>`** runs against a recorded or synthetic workspace with writes applied in
  memory; a synthetic demo workspace ships in `fixtures/demo` (`mise run demo`).
- **`tern-multica --version`** (also `tern-multica version`).
- Release binaries for Linux (amd64, arm64), macOS (amd64, arm64) and Windows (amd64).

[Unreleased]: https://github.com/theblazehen/tern-multica/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/theblazehen/tern-multica/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/theblazehen/tern-multica/releases/tag/v0.1.0
