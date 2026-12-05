# Testing

How tern-multica is tested, how to run the checks, and the known limitations that remain.

- [Running the checks](#running-the-checks)
- [What the unit tests cover](#what-the-unit-tests-cover)
- [The key walk](#the-key-walk)
- [Performance benchmarks](#performance-benchmarks)
- [Running the real binary against a fake server](#running-the-real-binary-against-a-fake-server)
- [Manual checks in Tern](#manual-checks-in-tern)
- [Known limitations](#known-limitations)

## Running the checks

The repository pins its tools with [mise](https://mise.jdx.dev); `mise tasks` lists everything.

```sh
mise run test          # go test -race ./... (needs cgo)
mise run test:quick    # go test ./...
mise run lint          # golangci-lint
mise run vet           # go vet ./...
mise run fmt:check     # gofmt
mise run ci            # the CI checks that need no network
```

Plain Go works too: `go test ./...`. Tests need no network, no Multica account and no Tern: they run
against the demo fixture through the production store and the in-memory replay
([Architecture](architecture.md#fixtures-and-the-replay-seam)).

## What the unit tests cover

| Area | Examples |
| --- | --- |
| `internal/api` | config discovery order (flags, env, the saved sign-in, CLI config, profiles, the agent-token realtime fallback) including the rule that a saved sign-in is never used with another server, error mapping, retry and `Retry-After` handling, the websocket handshake, auth rejection and reconnect reporting against `httptest` servers |
| `internal/auth` | callback host validation (loopback and RFC 1918 accepted, hostnames refused) and binding choice, token prefixes, the browser flow against an `httptest` API (missing token and wrong state refused, one-shot callback, timeout, cancel, mint refused, the JWT never reused), the login file (round trip, `0600`/`0700`, atomic replace, removal), the workspace rule |
| `internal/cli`, `internal/signin` | `tern-multica login` end to end against a fake web app and API (`--no-browser` link, the web app URL question, the numbered workspace prompt, `--token` forms and prefix check), `logout`, the startup check that turns a 401 into the sign-in page; the in-pane page's states (choose, app URL, waiting with the link and SSH hint, paste a token, workspace picker, no workspace) and what each saves |
| `internal/store`, `internal/store/query` | lazy loading and invalidation, back-off after failures, optimistic writes and rollback, event application, pins on disk, the filter / sort / group engine against the web app's semantics, shared snapshots and goroutine stability |
| `internal/fixture` | replay of recorded responses and of writes, emitted events |
| `internal/kit`, `internal/theme` | glyph and tone mapping, label palette slots and text colour, initials, row variants, error explanations, stylesheet structure |
| views | run-confirm rules, date parsing, autopilot cron and form validation, agent presence, list batches and filters, board moves and swimlanes, time in status, layout budgets, legends matching what keys do |
| shells | mode selection and boundaries, navigation order, state kept across resizes, nav overflow, folder building and rail fitting, pane focus and key routing, the reading pane's debounce |
| `internal/doctor` | each check against fake servers (the `login` line too, with a saved sign-in and with one skipped for another server), exit codes, and that no token is ever printed |
| `tools/fakeserver` | the browser sign-in end to end against the fake: an HTTP client following redirects stands in for the browser |

## The key walk

The legend at the bottom of the pane is the user's only key reference, so it must be true. An opt-in test
walks every view in compact, companion and management mode on the demo fixture, presses every key the
legend advertises, and reports keys the shell takes before the view (collisions) and keys after which the
rendered tree did not change (dead keys):

```sh
TM_KEYWALK=1 go test ./internal/app -run KeyWalk -v
```

A few reports are expected by design: `k`, `up` and `left` on the first row, a tab key on the tab already
shown, "today" when the chart is already at today, and `enter` in management-mode lists, where the shell
moves focus to the reading pane after the view acts.

## Performance benchmarks

Benchmarks run on a generated 5000-issue workspace:

```sh
go run ./tools/genbig -in fixtures/demo -out out/big -n 5000
go test -run '^$' -bench . ./internal/store ./internal/view/list ./internal/view/board ./internal/view/detail ./internal/view/inbox
```

They measure store reads, list computation phases, and rendering the list, board, inbox and an issue
with hundreds of comments. `TM_BIG=<dir>` points them at another fixture; without one they skip. The
store keeps the issue set as a shared read-only snapshot with indexes and memoises list results, so
cursor movement and redraws do not re-filter or re-sort the workspace.

## Running the real binary against a fake server

`tools/fakeserver` serves a fixture over real HTTP and `/ws` through the same in-memory replay, so writes
apply and events stream, and injects failures. It never talks to a real server.

```sh
go run ./tools/fakeserver -fixture fixtures/demo -addr 127.0.0.1:8787 -schedule '20s=429,30s=ok,40s=delete:NW-42' -ws drop=15s
MULTICA_SERVER_URL=http://127.0.0.1:8787 MULTICA_TOKEN=mul_xxxxxxxx MULTICA_WORKSPACE_ID=<workspace_id from fixtures/demo/meta.json> tern-multica
```

Failure modes (`-fail` at start or as `-schedule` steps): `401`, `403`, `429` (with `Retry-After`), `500`,
`502`, `503`, `hang`, `slow=<d>`, `flaky=<p>`; `-ws ok|reject|none|drop=<d>` for the socket; `-empty` for a
brand-new workspace; `-weird` for very long, emoji, right-to-left, CJK and combining-mark titles; `-token` to
accept only one token. Requests for another workspace get 404.

It also plays the web app's part in the browser sign-in: `GET /login?cli_callback=…&cli_state=…` checks
the callback like the web app (http, loopback; RFC 1918 IPv4 with `-allow-private-callback`) and
redirects to it with a fake session token, `POST /api/tokens` mints a `mul_` token for that session
token only, and the minted tokens work everywhere. `-workspaces 0..3` lists that many workspaces. With
the real binary and no browser:

```sh
go run ./tools/fakeserver -addr 127.0.0.1:8787 -token mul_only -workspaces 3 &
XDG_CONFIG_HOME=$(mktemp -d) sh -c 'tern-multica login --no-browser --server-url http://127.0.0.1:8787 --app-url http://127.0.0.1:8787; tern-multica doctor'
curl -sL '<the printed link>'   # in another shell: the stand-in browser; then answer the workspace question
```

Use it to check first-run and failure behaviour: the sign-in page, error cards that name the problem and
the fix, back-off instead of request storms, `Reconnecting` and `Polling` in the data-source indicator,
and recovery when the server comes back. The screenshot scenes `signin`, `signin-compact` and
`signin-flow` (`tools/screenshots`) drive the in-pane sign-in in headless Tern this way, with `$BROWSER`
set to a stand-in that loads the link.

## Manual checks in Tern

Layout and styling need a real Tern. A useful pass:

- run `go run ./cmd/tern-multica --source fixture:fixtures/demo` in a column beside another pane
  (compact), a medium window or a strip under it (companion), and a full screen (management), in light and
  dark;
- resize live across the breakpoints and check that the view, the selection, open sheets and the pinned
  ticket survive;
- add `--debug` to see the measured columns, rows and density;
- walk each view's legend by hand and with the pointer.

## Known limitations

- **Row and pixel estimates.** TSP reports neither pane heights in pixels nor the display scale. Views
  budget rows from the terminal's row count at an assumed 16 px per row, which holds when the UI font
  follows the terminal font; a very different UI font size can leave space unused or clip a last row.
- **Folder digits stop at 9** in management mode; Inbox, Chat, Autopilots and Agents are reached with
  `j`/`k` or `[`/`]`.
- **In a short strip under the agent** the companion list keeps about six rows, and a peeked issue
  starts below the fold (the page scrolls).
- **Management mode renders several times** when a not-yet-loaded issue opens, because its detail
  sections arrive separately.
- The create form's date fields do not preselect their value on open as the issue panel's prompts do.
- The browser sign-in is tested against the fake server and the real web app's hand-off page, but a
  complete sign-in against a real server needs a person in the browser.
- Writes are covered against `httptest` servers and the fixture replay; see
  [API coverage](api-coverage.md#how-well-this-is-verified).
