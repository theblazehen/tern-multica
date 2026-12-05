# Contributing to tern-multica

Thanks for your interest! Bug reports, ideas and pull requests are all welcome. For anything bigger
than a small fix, please open an issue first so we can agree on the shape before you spend time on it.

By taking part you agree to the [code of conduct](CODE_OF_CONDUCT.md). Contributions are licensed
under the project's [GPL-3.0](LICENSE).

## Setup

You need:

- **Go** (the minimum version is in [`go.mod`](go.mod)) and, for the race-detector tests, a C
  compiler (cgo).
- **[mise](https://mise.jdx.dev)** (recommended): it installs the pinned Go toolchain and the dev
  tools (golangci-lint, govulncheck, gitleaks, actionlint, goreleaser) and runs the project's tasks.
- **[Tern](https://github.com/stencil-hq/tern-sdk)** to see the real UI. Without Tern the app prints a
  plain-text page and exits, which is enough for most logic work.

You do **not** need a Multica account: the repository ships a synthetic demo workspace.

```sh
git clone https://github.com/theblazehen/tern-multica
cd tern-multica
mise install       # pinned tools from mise.toml
mise tasks         # list the tasks
mise run demo      # run against the demo workspace in fixtures/demo
```

Inside a Tern window, run the app in a pane next to your shell or agent:

```sh
mise run build
tern split @focused right --cwd "$PWD" -- ./bin/tern-multica --source fixture:fixtures/demo
```

Against a real server, sign in with `./bin/tern-multica login` (or as described in
`tern-multica --help`, e.g. `MULTICA_TOKEN=mul_xxxxxxxx MULTICA_WORKSPACE_SLUG=northwind`), and use
`mise run doctor` when something does not connect. To work on the sign-in itself without an account,
point `login` and the app at `tools/fakeserver` ([Testing](docs/testing.md#running-the-real-binary-against-a-fake-server)).

## Tasks

| Task | What it does |
| --- | --- |
| `mise run fmt` | `gofmt -w .` |
| `mise run vet` | `go vet ./...` |
| `mise run lint` | golangci-lint with [`.golangci.yml`](.golangci.yml) |
| `mise run test` | `go test -race ./...` |
| `mise run test:quick` | tests without the race detector |
| `mise run cover` | coverage report in `out/coverage.html` |
| `mise run tidy` | fails if `go.mod`/`go.sum` need `go mod tidy` |
| `mise run vuln` | govulncheck |
| `mise run secrets` | gitleaks over the history and the working tree |
| `mise run build` | `bin/tern-multica` for this machine |
| `mise run build-all` | cross-compiled binaries in `dist/` |
| `mise run release-check` | validates the GoReleaser config and builds a local snapshot release |
| `mise run demo` | runs against the demo workspace |
| `mise run gen-demo` | regenerates `fixtures/demo` |
| `mise run doctor` | `tern-multica doctor` |
| `mise run screenshots` | regenerates the README screenshots from the demo workspace (needs Tern) |
| `mise run ci` | the offline CI checks: fmt check, vet, lint, tidy, race tests |

Without mise, the plain `go` commands in [`mise.toml`](mise.toml) work just as well.

## Tests

Tests need neither Tern nor a network: views render against the fixtures in [`fixtures/`](fixtures)
through the same in-memory replay that `--source fixture:<dir>` uses, and API code is tested against
local HTTP test servers. Run `mise run test` before you push. CI runs the same suite on Linux, macOS
and Windows, plus gofmt, vet, golangci-lint, `go mod tidy`, govulncheck, a secret scan, a docs link
check and cross-compilation for every release platform.

If you change the demo data generator, run `mise run gen-demo` and commit the regenerated fixture
with your change. Fixtures and screenshots must only ever contain synthetic data, never a real
workspace.

## Pull requests

- Keep each pull request to one change, with tests for new behaviour.
- Update the docs in [`docs/`](docs) and the README when keys, flags or behaviour change, and add a line
  under **Unreleased** in [`CHANGELOG.md`](CHANGELOG.md) for anything a user would notice.
- For UI changes, check the three layout modes (compact, companion and management; `--mode` forces
  one) in light and dark, and attach before/after screenshots taken against the demo workspace.
- Never log, print or store a token. See [SECURITY.md](SECURITY.md).

### Commit messages

Use a short imperative subject, prefixed with the area it touches, and explain the *why* in the body
when it is not obvious:

```text
board: show the column count next to hidden columns

The count was only visible after unhiding, so empty-looking boards were confusing.
```

Common prefixes are a view or package name (`board`, `inbox`, `store`, `api`), `shell`, `docs`,
`ci` and `deps`.

## Adding a view

A view is a package under `internal/view/<name>` that registers itself from `init()` with
`app.RegisterView`, and is blank-imported in [`internal/allviews`](internal/allviews/allviews.go).
Views read from the store, never block on the network, render their own loading, empty and error
states, and work at all three densities. [`docs/architecture.md`](docs/architecture.md) explains the
view, shell and store contracts in detail; the existing views in [`internal/view`](internal/view) are
good examples.

## Releases

Maintainers tag `vX.Y.Z` on `main`; the release workflow builds the binaries with GoReleaser and
publishes a GitHub Release with checksums and generated notes. Move the **Unreleased** changelog
entries under the new version first.
