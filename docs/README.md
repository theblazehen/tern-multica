# tern-multica documentation

tern-multica is a [Tern](https://github.com/stencil-hq/tern-sdk)-native client for the
[Multica](https://multica.ai) issue tracker. It runs in a Tern pane next to your coding agent, talks to
the Multica HTTP API, and adapts its layout to the width of the pane.

![A tour of tern-multica: resizing the pane switches between the compact, companion and management layouts](images/tour.webp)

**Using it**

- [Usage](usage.md): signing in, tokens, flags and environment, keys, pinning a ticket to a pane, run
  confirmation, plain mode, `doctor`, troubleshooting.
- [Views](views.md): every view (Home, This window, Issues, Board, Gantt, Frontier, Inbox, Projects,
  Chat, Autopilots, Agents, Search, the issue panel) with its actions and keys.
- [Layouts](layouts.md): the compact, companion and management modes and how the pane width picks one.

**How it works**

- [Architecture](architecture.md): package map, data flow from the API through the store to the views,
  optimistic writes, the event loop, fixtures, and how to add a view or a shell.
- [API coverage](api-coverage.md): the Multica endpoints used, parity with the web app, known gaps and
  where the app is deliberately more careful.
- [Realtime](realtime.md): the websocket protocol, how events update the cache, reconnects and the
  polling fallback.
- [Styling](styling.md): how the web app's look is rebuilt with Tern stylesheets, the kit helpers and
  what TSP stylesheets cannot do.
- [Testing](testing.md): running the checks, the key walk, benchmarks, the fake server and known
  limitations.
