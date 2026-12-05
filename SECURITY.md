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

- The token is read from `--token`, `MULTICA_TOKEN` or the `multica` CLI's config file, and is only
  ever sent to the Multica server you configured: as an `Authorization` header on HTTP requests and in
  the first frame of the realtime socket (never in a URL).
- It is never printed, logged, written to disk or shown in the UI. `tern-multica doctor` reports the
  token's *kind* (personal access token or agent task token), not its value.
- Prefer `MULTICA_TOKEN` or the CLI config over `--token`: command-line flags are visible to other
  users of the machine in the process list.
- Use the least-privileged token that does the job, and revoke it in Multica (Settings → API tokens)
  if it may have leaked.

If you find a way tern-multica exposes a token, that is a vulnerability: please report it as above.
