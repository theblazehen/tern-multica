# Fixtures

`fixtures/demo` is a made-up Multica workspace for trying the app without an account, for the
screenshots and for the tests. Nothing in it is real.

- **Workspace:** Northwind, slug `northwind`, issue prefix `NW`. You are Maya Chen; Tomas Berg, Priya Nair and
  Sam Okafor are teammates. Atlas is the coding agent and Pixel the design and QA agent.
- **Content:** about 270 issues across five projects (Website relaunch, Mobile app, Platform, Billing, Docs), with
  comments, activity, sub-issues, blockers, pull requests, agent runs and their transcripts (four running, a few
  failed), an inbox, chats with Atlas (one reply still streaming), three autopilots with run history, saved views and pins.
- **Pinned demo issue:** `NW-42` "Ship the v2 onboarding flow", in review with Atlas.
- **Clock:** `meta.json` freezes "now" at 2026-12-03 14:00 UTC, so relative times and dates stay the same in every run.

Run the app on it:

```sh
go run ./cmd/tern-multica --source fixture:fixtures/demo
```

Writes (status changes, comments, pins, ...) apply in memory and are gone when the app exits.

## Layout

Each file is one recorded `GET` response, named after the request path: `api/issues/<id>/comments.json`
answers `GET /api/issues/<id>/comments`, and a query string becomes `@<sorted query>`
(`api/issues@limit=100&offset=100.json`). `meta.json` holds the workspace id, the frozen clock and the
"Demo data" banner the app shows. `internal/fixture` replays the directory as a small in-memory server.

## Regenerate

The fixture is generated; do not edit it by hand. Change `tools/gendemo` and run:

```sh
go run ./tools/gendemo            # rewrites fixtures/demo
```

The output is deterministic (fixed seed, ids derived from names), so an unchanged generator reproduces
the same files.

For performance work, `tools/genbig` grows a copy to thousands of issues (written under `out/`, which is
not committed):

```sh
go run ./tools/genbig -in fixtures/demo -out out/big -n 5000
```

`cmd/tern-multica/record` records a fixture from a live server (GET requests only) into
`fixtures/recorded`. Recorded fixtures contain your workspace's data: keep them out of the repository.
