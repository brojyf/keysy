# Keysy CLI

Go command-line tool built with Cobra.

| Command | Action |
|---|---|
| `keysy login` | Sign in with Google in the browser |
| `keysy whoami` | Print the email address of the signed-in account |
| `keysy init` | Choose an organization and a service, and save them in `.keysy.json` |
| `keysy pull` | Write the service's secrets to `.env` (`-o` selects another file) |
| `keysy run -- <command>` | Run a command with the service's secrets as environment variables |
| `keysy logout` | End the session and remove it from this device |

`.keysy.json` has no secrets, so commit it. `pull` and `run` also find it in a parent
directory. Prefer `run`, because it writes no secrets to disk. `pull` does not replace
a file that it did not create, unless you use `--force`. `run` exits with the exit code
of the command.

Developers can read only the services assigned to them. The Owner and Admins can read
all services.

A sign-in is a Supabase session from the `auth` service. It ends after 30 days
without use. A new login ends the previous session on this device. If the server
cannot end it, `keysy login` shows a warning.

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

To use other services, set both `KEYSY_API_URL` and `KEYSY_AUTH_URL`, such as
`http://localhost:8081` and `http://localhost:8080`. If only one is set, commands
stop with an error. Each API URL has its own session.

Rules for commands and exit codes are in `AGENTS.md`.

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
