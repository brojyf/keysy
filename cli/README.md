# Keysy CLI

Go command-line tool built with Cobra.

| Command | Action |
|---|---|
| `keysy login` | Sign in with Google in the browser |
| `keysy whoami` | Print the email address of the signed-in account |
| `keysy logout` | End the session and remove it from this device |

A sign-in is a Supabase session from the `auth` service. It ends after 30 days
without use. A new login ends the previous session on this device.

`keysy login` listens on a random port of `127.0.0.1`, and the browser sends the
code there. The browser must run on the same computer, so sign-in over SSH does
not work yet.

## Develop

```sh
go build -o /tmp/keysy .
/tmp/keysy --help
go test ./...
go vet ./...
```

Set the version of a release with
`-ldflags "-X github.com/brojyf/keysy/cli/cmd.version=1.2.3"`.

To use other services, set `KEYSY_API_URL` and `KEYSY_AUTH_URL`, such as
`http://localhost:8081` and `http://localhost:8080`. Each API URL has its own session.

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

## Token storage

`internal/credential` keeps the access and refresh tokens in the system credential store: macOS
Keychain, Windows Credential Manager, or Linux Secret Service. If that store does
not save them, they go to `keysy/credentials.json` in the user's configuration
directory, as plain text with mode 0600, and the command must warn the user. Causes are
no store, no answer in 60 seconds, or a session over the store's size limit
(2560 bytes on Windows).

`Load` reads the file first, because a token is there only when the system store did
not accept it. After a save to the system store, remove the old token from the file.

If the system store gives no answer, `Load` returns `ErrNoAnswer`, not `ErrNotSignedIn`,
because a sign-in can still be there. `login` then saves to the file without a second wait.

`Save` and `Delete` return the system store's error apart from their own error. The
operation succeeded with the file only, so warn the user and continue.
