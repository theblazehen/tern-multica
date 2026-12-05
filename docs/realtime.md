# Realtime and polling

tern-multica keeps its cache current the way the Multica web app does: it listens on Multica's
websocket (`/ws`) for change events and refetches what they touch. When the socket is not available it
polls. This page describes both, for users who want to know what the freshness dot means and for
contributors working on `internal/api/realtime.go` and `internal/store/sync.go`.

- [The freshness indicator](#the-freshness-indicator)
- [Connecting](#connecting)
- [What the server sends](#what-the-server-sends)
- [How events update the cache](#how-events-update-the-cache)
- [Heartbeat and reconnect](#heartbeat-and-reconnect)
- [Polling fallback](#polling-fallback)
- [Fixtures](#fixtures)
- [Debugging](#debugging)

## The freshness indicator

Every layout shows the data source as a toned dot and a word, with the reason in its tooltip
([Layouts](layouts.md#what-every-mode-shares)):

| Shown | Meaning |
| --- | --- |
| `Connecting` | the app started and the socket has not authenticated yet |
| `● Live` (green) | the websocket is connected and authenticated |
| `Reconnecting` (amber) | the socket dropped or a dial failed; the client is retrying with backoff |
| `Polling` | no websocket (agent task token, or the socket was refused); the app polls every 15 s |
| `Fixture` | replaying a recorded or demo fixture; no network |

## Connecting

1. `GET wss://<host>/ws?workspace_id=<uuid>` (or `workspace_slug=`), with `client_platform=tern-multica`.
   No `Origin` header is sent; the token is never put in the URL.
2. Within 10 s the client sends its first text frame:
   `{"type":"auth","payload":{"token":"mul_…"}}`.
3. The server answers `{"type":"auth_ack"}`. A refusal is a raw frame without a `type`, such as
   `{"error":"invalid token"}` or `{"error":"not a member of this workspace"}`, followed by a close.
   The client then stops with `api.ErrRealtimeAuth` and the store switches to polling.

Only personal access tokens (`mul_…`) and session JWTs authenticate on `/ws`. Agent task tokens (`mat_…`)
are refused, so with a `mat_` token the app polls from the start, unless a personal token for the socket
is available: `--realtime-token` / `MULTICA_REALTIME_TOKEN`, or the `mul_` token of the multica CLI config
when it is for the same workspace ([Usage](usage.md#signing-in)).

The websocket library is `github.com/coder/websocket`.

## What the server sends

- On connect the server subscribes the connection to the workspace, the user and the user's private
  member room. No explicit `subscribe` frame is needed (the web client sends none either).
- Each text frame is one JSON envelope:
  `{"type":"issue:updated","payload":{…},"actor_id":"…","actor_type":"member|agent|system"}`.
  Control frames (`pong`, `auth_ack`, `subscribe_ack`, `unsubscribe_ack`, `subscribe_error`) are dropped by
  `api.ParseFrame`; unknown types are ignored.
- Inbox, `issue_unread` and invitation events go only to their recipient. Chat events and chat-task
  transcripts go only to the session's creator. The server strips tool input and output from
  `task:message` for readers who may not see them.
- The server replays nothing after a reconnect.

Payload structs live in `internal/api/events.go` (`api.Ev*` constants, `Event.Refs()` for the ids an
event touches, `Event.Kind()` for its resource kind).

## How events update the cache

Like the web app, the store treats most events as invalidation signals. Where the payload carries the
new state it writes it directly.

| Event | Store action |
| --- | --- |
| `issue:created`, `issue:updated` | write `payload.issue` into the issue set (labels kept), invalidate its timeline; a status or parent change also refreshes issue-derived data such as child progress |
| `issue:deleted` | remove the issue |
| `issue_labels:changed` | write the labels and revision |
| `issue_properties:changed` | write the custom properties |
| `issue_unread:changed`, `subscriber:*` | refetch unread / subscribed ids |
| `comment:*`, `reaction:*` | refetch that issue's comments and timeline; bump its last activity so lists sorted by activity reorder |
| `activity:created` | refetch that issue's timeline |
| `task:message` | merge into the run transcript by `seq` |
| other `task:*` | refetch the agent task snapshot and the issue's runs (and the chat session, for chat tasks) |
| `inbox:*` | refetch the inbox |
| `chat:*` | refetch sessions and that session's messages |
| `autopilot:*` | refetch autopilots |
| `pin:*`, `issue_view:*`, `label:*`, `property:*`, `issue_status:*`, `project:*`, `member:*`, `agent:*`, `squad:*`, `runtime:*`, `workspace:*`, `pull_request:*` | invalidate that catalog |

Invalidation is stale-while-revalidate: entries read in the last two minutes refetch at once, the rest
on their next read. After a reconnect the store invalidates everything and reloads the issue set, since
events missed while disconnected are lost. Handlers are idempotent; the app does not filter out its own
events.

## Heartbeat and reconnect

- The server pings every 54 s and drops a connection that has not answered within 60 s; the library
  answers pings while reading. The client also sends `{"type":"ping"}` every 25 s, so a dead TCP
  connection is noticed between server pings.
- Reconnect delay: `min(1 s · 2ⁿ, 30 s)` with ±20 % jitter, as in the web client. The attempt counter
  resets after `auth_ack`. Every failed dial emits a disconnect event with the reason, so the indicator
  says `Reconnecting` instead of a stale `Live`.
- If the realtime client stops for good (for example the token is refused), the store switches to
  polling.

## Polling fallback

Every 15 s (`store.Options.PollInterval`) the store:

- fetches the most recently updated page of issues and merges the ones whose revision or `updated_at`
  changed; if the total count differs from the cache it reloads the whole set;
- invalidates the task snapshot, runs, inbox, chat, comments, timelines, autopilots and unread ids, so
  whatever was read in the last two minutes refetches.

Polling keeps lists, the board and the inbox current within a poll interval. Chat replies and run
transcripts still arrive, but in steps rather than streamed.

## Fixtures

With `--source fixture:<dir>` the in-memory replay (`internal/fixture`) emits the same events on its own
bus after each write, so the store's realtime path is exercised without a network. An in-flight chat
turn in a fixture streams one transcript message every 2 s and then completes with `chat:done`. See
[Architecture](architecture.md#fixtures-and-the-replay-seam).

## Debugging

`tern-multica doctor` checks the websocket handshake (see [Usage](usage.md#doctor)). For a closer look,
the recorder can listen read-only and print event types and payload keys:

```sh
go run ./cmd/tern-multica/record -ws-probe 30s
```

It uses the same credential discovery as the app and never prints the token.
