# AGENTS.md

`cli` is the Go command-line tool built with Cobra. `README.md` describes its
commands, development, and token storage.

## Rules for commands

- Results go to stdout. Errors and warnings go to stderr. Never print a token.
- Get a client from `signedInClient`. It refreshes an expired access token.
- Hold `lockSession` to refresh, replace, or delete the session. A refresh token
  works once, and Supabase can end the session if two processes use the same one.
- Return errors from `RunE`; `cmd/errors.go` prints them and sets the exit code.
- Wrap `Args` with `usageArgs`, so an argument mistake exits with 2.

Scripts depend on these exit codes, so do not change them.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | The command failed |
| 2 | Wrong command, flag, or argument |
| 4 | Not signed in |
