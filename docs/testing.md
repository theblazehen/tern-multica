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
| `internal/api` | config discovery order (flags, env, CLI config, profiles, the agent-token realtime fallback), error mapping, retry and `Retry-After` handling, the websocket handshake, auth rejection and reconnect reporting against `httptest` servers |
| `internal/store`, `internal/store/query` | lazy loading and invalidation, back-off after failures, optimistic writes and rollback, event application, pins on disk, the filter / sort / group engine against the web app's semantics, shared snapshots and goroutine stability |
| `internal/fixture` | replay of recorded responses and of writes, emitted events |
| `internal/kit`, `internal/theme` | glyph and tone mapping, label palette slots and text colour, initials, row variants, error explanations, stylesheet structure |
| views | run-confirm rules, date parsing, autopilot cron and form validation, agent presence, list batches and filters, board moves and swimlanes, time in status, layout budgets, legends matching what keys do |
| shells | mode selection and boundaries, navigation order, state kept across resizes, nav overflow, folder building and rail fitting, pane focus and key routing, the reading pane's debounce |
| `internal/doctor` | each check against fake servers, exit codes, and that no token is ever printed |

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

Use it to check first-run and failure behaviour: the sign-in page, error cards that name the problem and
the fix, back-off instead of request storms, `Reconnecting` and `Polling` in the data-source indicator,
and recovery when the server comes back.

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
- There is no in-app sign-in: tokens come from flags, the environment or the multica CLI config.
- Writes are covered against `httptest` servers and the fixture replay; see
  [API coverage](api-coverage.md#how-well-this-is-verified).
