# Security policy

## Supported versions

Security fixes go into the latest release. Please upgrade to it before reporting.

## Reporting a vulnerability

Please do **not** open a public issue for security problems. Report them privately through
[GitHub's private vulnerability reporting](https://github.com/theblazehen/tern-multica/security/advisories/new)
(the repository's **Security** tab → **Report a vulnerability**).

Include what you found, how to reproduce it, the version (`tern-multica --version`) and the impact you
expect. You should get a first answer within a week. Once a fix is released, the advisory is published
and you are credited unless you prefer otherwise.

Problems in the Multica server or web app belong to the
[Multica project](https://github.com/multica-ai/multica); problems in Tern itself belong to the
[Tern SDK](https://github.com/stencil-hq/tern-sdk).

## How tern-multica handles your token

- The token comes from `tern-multica login` (a browser sign-in, or `login --token`), `--token`,
  `MULTICA_TOKEN` or the `multica` CLI's config file, and is only ever sent to the Multica server it
  belongs to: as an `Authorization` header on HTTP requests and in the first frame of the realtime socket
  (never in a URL). A saved sign-in is ignored when another server is asked for.
- `tern-multica login` saves the token in `$XDG_CONFIG_HOME/tern-multica/login.json` (by default
  `~/.config/tern-multica/login.json`), a `0600` file in a `0700` directory, written atomically. Nothing
  else is written to disk, and the multica CLI's config is never written. `tern-multica logout` deletes
  the file.
- The browser sign-in's session token (a JWT) is used once to create a personal access token
  (`POST /api/tokens`, 90 days) and then dropped. The callback listener runs only during the sign-in,
  accepts one callback with the random `state` it sent, and is closed afterwards.
- Tokens are never printed, logged or shown in the UI. `tern-multica doctor` reports where the token
  came from and its *kind* (personal access token or agent task token), not its value.
- Prefer `tern-multica login`, `MULTICA_TOKEN` or the CLI config over `--token`: command-line flags are
  visible to other users of the machine in the process list.
- Use the least-privileged token that does the job, and revoke it in Multica (Settings → API tokens)
  if it may have leaked.

If you find a way tern-multica exposes a token, that is a vulnerability: please report it as above.
