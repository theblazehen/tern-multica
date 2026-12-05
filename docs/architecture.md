# Architecture

A guide for contributors: how the code is organised, how data flows from the Multica API to the screen,
and how to add a view or a shell.

- [Package map](#package-map)
- [Data flow](#data-flow)
- [Signing in](#signing-in)
- [The store](#the-store)
- [Writes](#writes)
- [Realtime and polling](#realtime-and-polling)
- [Views](#views)
- [Shells](#shells)
- [The event loop](#the-event-loop)
- [Look and feel](#look-and-feel)
- [Fixtures and the replay seam](#fixtures-and-the-replay-seam)
- [Testing strategy](#testing-strategy)
- [Adding a view](#adding-a-view)

## Package map

```text
cmd/tern-multica            main: cli.Main() with every view and shell registered (internal/all)
cmd/tern-multica/record     records a read-only fixture of a live workspace; also a /ws probe
internal/cli                flags, `login` / `logout` / `doctor` / `version` subcommands, the sign-in loop, opens the store, runs the app
internal/auth               browser sign-in (the multica CLI's flow), the saved login file, token and workspace rules; no UI
internal/signin             the interactive in-pane sign-in page (a Tern surface of its own, before the app's)
internal/doctor             --help text, the plain-text sign-in steps, `tern-multica doctor`
internal/api                REST client, config discovery, errors and retries, the /ws realtime client, event types
internal/domain             Multica API types (JSON tags match the server; unknown fields are ignored)
internal/store              cached resources, change notifications, optimistic writes, realtime/polling, local pins
internal/store/query        pure filter / sort / group engine with the server's semantics (the web's TableQuery)
internal/fixture            fixture recorder and replay (an http.RoundTripper with in-memory writes and events)
internal/app                View and Shell interfaces, registries, per-run Ctx, the event loop
internal/kit                shared UI vocabulary: rows, glyphs, chips, avatars, legend, pickers, error explanations
internal/theme              global stylesheets (the web app's look)
internal/shell/adaptive     default shell: compact and companion layouts, hands wide panes to mail
internal/shell/mail         management layout: folders, list, reading pane
internal/shell/chrome       pieces the shells share (page card, footer, data source, pinned ticket, Search/New)
internal/shell/tabs         minimal reference shell
internal/view/*             one package per view (home, window, list (+ filter), board, gantt, frontier,
                            inbox, projects, views, chat, autopilots, agents), plus shared components:
                            detail (the issue panel), create (the create-issue form), search (the overlay),
                            needpat (the "needs a personal token" card)
internal/all, allviews      blank imports that register every shell and view
tools/                      developer tools: demo and large fixture generators, a fake Multica server
fixtures/demo               the bundled demo workspace (Northwind)
```

## Data flow

```text
Multica REST ──► api.Client ──► store (cache, query engine) ──► views ──► shell ──► tern.View ──► Tern
Multica /ws  ──► api.Realtime ──► store.Apply (write or invalidate) ──► Subscribe() ──► redraw
key / pointer ──► shell.Key ──► view.Key ──► store mutation (optimistic) ──► api.Client ──► Multica
```

- **`internal/api`** knows HTTP and nothing about the UI. `api.DiscoverConfig` resolves flags, environment,
  the saved sign-in and the multica CLI config ([Usage](usage.md#signing-in)). `Client` sets the bearer
  token and workspace headers, decodes errors into `*api.Error`, and retries idempotent requests on
  429/503. `Realtime` maintains the websocket.
- **`internal/store`** is the only thing views read from. It has no UI imports.
- **Views** read snapshots from the store during `Render`, never block on the network, and draw their own
  loading, empty and error states. They call store mutations from key and pointer handlers.
- **Shells** lay views out and route keys; the **event loop** in `internal/app` re-renders when the store
  changes.

## Signing in

```text
cli.Main ─► preflight: api.DiscoverConfig + GET /api/me ─ ok ─► store.Open ─► app.Run
                │ ErrNoToken, ErrNoWorkspace, 401 (typed, errors.Is)
                ▼
   in Tern: signin.Run (its own surface) ─► auth.Flow / paste a token ─► workspace ─► auth.Store.Save
                │                                     result applied as flags for this process ─► loop
   outside Tern or --plain: doctor.SignInText, exit 2
```

- **`internal/auth`** has no Tern or UI imports, and `internal/api` imports it (not the other way round).
  `auth.Start` binds the one-shot callback listener (`ResolveCallbackBinding`, the multica CLI's rules), and
  builds `<app>/login?cli_callback=…&cli_state=…`; `Flow.Wait` takes the browser's JWT from the callback,
  mints a 90-day `mul_` token (`POST /api/tokens`), verifies it (`GET /api/me`) and drops the JWT. The
  browser opener and the `http.Client` are injectable. `auth.Store` is the login file
  (`$XDG_CONFIG_HOME/tern-multica/login.json`, `0600` in a `0700` directory, written to a temporary file
  and renamed). `ChooseWorkspace` holds the one / several / none rule.
- **Discovery** fills each setting from flag, environment, the saved login, the multica CLI config, then the
  defaults. The saved login is skipped entirely when a flag or the environment names another server, so a
  token never reaches a server that did not issue it; the same check guards borrowing its token for the
  websocket. `Config.Saved` tells `doctor` what happened.
- **`internal/signin`** is a small state machine (choose → app URL when unknown → waiting → workspace →
  done; or paste a token) drawn on its own screen surface with the app's stylesheets. Background work
  (the flow, token checks, workspace lists) updates the model under a mutex and asks for a redraw; a
  1 s ticker drives the countdown. On success it saves the login and returns a `Result`, which `cli`
  applies as flags, so the same process continues into `store.Open` and `app.Run`, which opens the app's
  surface in the same pane.
- **`tern-multica login`** (`internal/cli/login.go`) runs the same flow from a shell: it prints the link
  and the SSH or LAN notes, prompts for the web app URL and the workspace on stdin, and never prints a
  token.

## The store

`store.Store` caches every resource the views read (issues, comments, timelines, projects, inbox, chat,
autopilots, agents, catalogs such as statuses, labels and members, and so on):

- **Lazy, cached, stale-while-revalidate.** A read returns the cached value and a `store.State`
  (`Loaded`, `Loading`, `Err`, `UpdatedAt`). The first read starts a fetch; when data lands the store
  notifies subscribers, and the view renders again. Invalidated entries refetch at once if they were read
  in the last two minutes, otherwise on their next read.
- **Back-off on failure.** A failed load retries after 2 s, doubling to 60 s (or the server's
  `Retry-After` when longer), so a broken server is not hammered by redraws.
- **Coalesced notifications.** `Subscribe()` returns a channel of `store.Change{Kind, IDs}`.
- **The issue set.** All issues of the workspace are loaded (paged `GET /api/issues`) and indexed by id and
  identifier. `Issues()` returns a shared read-only snapshot: callers must copy before sorting or editing.
- **Lists.** `store.List(spec)` evaluates a list spec (the web's TableQuery: scope, filters, sort,
  grouping) over the issue set with `internal/store/query`, memoised by input. The Issues view pages the
  same spec from the server (`POST /api/issues/table/groups|rows|facets`) in live mode, as the web app does,
  and uses the local engine against fixtures so in-memory edits regroup at once.
- **Local pins.** `store.Pins()` keeps each pane's pinned ticket under `$XDG_STATE_HOME/tern-multica/pins/`
  (in memory for fixtures). See [Usage](usage.md#pinning-a-ticket-to-a-pane).

## Writes

Mutations live on the store (`internal/store/mutate.go`, `extra.go`). Each one applies its effect to the
cache immediately, calls the server, and then either replaces the optimistic value with the server's
response or restores the previous value and returns the error. Views show the error as a toast. Issue
updates use `api.IssueUpdate`, whose key-presence semantics match the server's (absent = unchanged,
`null` = clear), and carry `suppress_run` or `stop_previous_assignee_runs` when the user chose so in a
confirmation ([run confirmation](usage.md#run-confirmation)).

## Realtime and polling

`store.Open` starts the websocket client when the token allows it, and a polling loop otherwise or when
the socket gives up. Events either write their payload into the cache (issues, labels, properties, run
transcripts) or invalidate the matching entries. After a reconnect everything is invalidated, since the
server does not replay missed events. The current mode (`Connecting`, `Live`, `Reconnecting`, `Polling`,
`Fixture`) is shown by every shell. Details: [Realtime](realtime.md).

## Views

A view implements `app.View` (`internal/app/app.go`):

| Method | Purpose |
| --- | --- |
| `ID()`, `Title()`, `Badge(c)` | registry id (`--view`), navigation label, an optional count |
| `Render(c, size)` | the content for the room the shell gives it; reads the store, never blocks |
| `Overlay(c, size)` | drawers, dialogs and pickers for the layer region, or nil |
| `Hints(c)` | the key legend for the current state |
| `Key(c, k)` | handle a key; return whether it was used |
| `Capturing()` | true while typing or in a modal state: the shell then passes every key through |
| `Open(c, ident)` | show an issue by identifier, if the view can |

Optional interfaces: `app.Paned` (`PaneListDetail` for list-like views the management layout pairs with
a reading pane), `app.Selector` (the issue under the cursor), and `app.Summarizer` (implemented by This
window for the pinned-ticket card).

`app.Size` tells a view its room: `Cols`, estimated `Rows`, `Density` (`Compact` < 70 columns, `Normal`
< 130, `Wide`), and `Master` when it is the list beside a reading pane. TSP does not report pixel heights,
so views treat `Rows` as an estimate for bounding lists, never for positioning.

Views that show a single issue embed the shared issue panel (`app.IssuePanel`, implemented by
`internal/view/detail` and constructed with `app.NewIssuePanel`), so editing works the same everywhere.
The create-issue form (`internal/view/create`) and the search overlay (`internal/view/search`) are shared
the same way.

`app.Ctx` is the per-run context handed to every call: the store, the options, the pane's window key,
`Redraw()`, `Toast()`/`Errorf()`, `Navigate(view, issue)` and `Suspend(fn)` (hands the terminal to
`$EDITOR`).

## Shells

A shell implements `app.Shell`: `Name()`, `Render(c, registry, size) tern.View` and
`Key(c, registry, k) bool`. `Render` returns a `tern.View` with `Main` (navigation and content), `Dock`
(legend bars) and `Layer` (the active view's overlay and toasts). The shell sees every key first unless
the active view is capturing, and returns true for keys it used; the rest go to the view. A shell is
layout and navigation only and must not reimplement view logic.

Register with `app.RegisterShell(name, factory)` in `init` and add a blank import to `internal/all`.
`internal/shell/tabs` is the smallest working example; `internal/shell/chrome` has the pieces the
built-in shells share. See [Layouts](layouts.md) for the shells' behaviour.

## The event loop

`app.Run` (`internal/app/run.go`) connects to Tern, opens a sans surface, installs every registered
stylesheet in name order, and then:

- renders on every key, resize and store change; store changes and redraw requests are coalesced
  (a 25 ms pause, then one render for everything queued), and a 30 s tick keeps relative times current;
- routes keys: a capturing view gets them all, else the shell, else the view; `q` and `ctrl+c` quit;
- recovers panics in renders and handlers: the stack goes to stderr once, handlers toast, and a render
  failure draws a "This view hit a bug" card while the rest of the app keeps working;
- falls back to plain text (`tern.Plain`) when TSP is unavailable or `--plain` is given.

## Look and feel

The web-app look comes from `internal/theme` (global sheets restyling Tern's stock kinds) and
`internal/kit` (helpers for rows, glyphs, chips and avatars). Views may add their own sheets with
`app.RegisterStyle`. See [Styling](styling.md).

## Fixtures and the replay seam

A fixture is a directory of recorded API responses, one JSON file per GET, named after the request path
(`api/issues@limit=100&offset=100.json`); non-2xx responses are stored as `*.error.json` and replayed with
their status. `meta.json` holds the workspace id, a frozen clock (`now`) for deterministic output, and the
banner the UI shows for authored demo data.

`--source fixture:<dir>` swaps the HTTP transport for `fixture.Replay`, an `http.RoundTripper` that:

- answers GETs from in-memory state, including filtered `/api/issues`, the `/api/issues/table/*` queries
  (through the same `store/query` engine) and computed lists;
- applies writes in memory (issue edits, moves, batches, labels, properties, comments, inbox, views, pins,
  projects, chat, autopilots and triggers) so every view stays coherent;
- emits the matching realtime events on its own bus, which the store consumes exactly like `/ws`.

Everything above the transport is the production code path, which makes fixtures the main tool for tests,
demos and screenshots. Sources of fixtures:

- `fixtures/demo`: the bundled fictional workspace, generated by `go run ./tools/gendemo`;
- `go run ./tools/genbig -in fixtures/demo -out out/big -n 5000`: a large workspace for performance work;
- `go run ./cmd/tern-multica/record -out fixtures/recorded`: a read-only recording of your own workspace
  (GET requests only; keep recordings of real data out of version control).

## Testing strategy

Unit tests sit next to the code (`go test ./...`). Pure logic (the query engine, layout math, run-confirm
rules, date parsing, colour mapping) is table-tested; views and shells are tested against the demo fixture
through the real store and replay. A key-walk test presses every key each view advertises, in every
mode, and reports keys that do nothing. `tools/fakeserver` serves a fixture over real HTTP and `/ws` with
injectable failures for exercising the real binary. Details: [Testing](testing.md).

## Adding a view

1. Create `internal/view/<name>` with a type implementing `app.View`, and register it in `init`:

   ```go
   func init() { app.RegisterView("name", func() app.View { return New() }) }
   ```

2. Add a blank import to `internal/allviews/allviews.go`. To give it a fixed place in navigation, add its
   id to `viewList` in `internal/app/app.go` (unlisted views go last) and to a folder group in
   `internal/shell/mail/folders.go` (otherwise it lands in the management layout's **More** group).
3. Read data from `c.Store` in `Render` and draw the four states: loading (`kit.Loading`), error
   (`kit.Failed`), empty (`kit.Empty`) and content. Never block on the network.
4. Lay out by `sz.Density` and `sz.Cols`; implement `app.Paned` and `app.Selector` if it is a list of
   issues that should pair with a reading pane.
5. Keep `Hints` truthful for every state: the legend is the user's only key reference, and the key-walk
   test checks it.
6. Use `kit` helpers and the theme's tokens for the look; register a view stylesheet only for what the kit
   does not cover.
7. Route every write through a store mutation, and ask before anything that could start an agent run.
8. Add tests against the demo fixture, and a section to [Views](views.md).
