# Keysy CLI

Go command-line tool built with Cobra.

| Command | Action |
|---|---|
| `keysy login` | Open the dashboard, ask for the code it shows, and store a token |
| `keysy whoami` | Print the email address of the signed-in account |
| `keysy init` | Choose an organization and a folder, and save them in `.keysy.json` |
| `keysy pull` | Write the folder's secrets to `.env` (`-o` selects another file) |
| `keysy run -- <command>` | Run a command with the folder's secrets as environment variables |
| `keysy logout` | Revoke the token and remove it from this device |

`.keysy.json` has no secrets, so commit it. `pull` and `run` also find it in a parent
directory. Prefer `run`, because it writes no secrets to disk. `pull` does not replace
a file that it did not create, unless you use `--force`. `run` exits with the exit code
of the command.

Only the Owner and Admins can read secrets. The audit log records each `pull` and `run`.

A token expires after 30 days without use. A new login revokes the previous
token on this device.

## Develop

```sh
go build -o /tmp/keysy .
/tmp/keysy --help
go test ./...
go vet ./...
```

To use other services, set `KEYSY_API_URL` and `KEYSY_DASHBOARD_URL`, such as
`http://localhost:8081` and `http://localhost:5173`. Each API URL has its own token.

## Rules for commands

- Results go to stdout. Errors and warnings go to stderr. Never print a token.
- Return errors from `RunE`; `cmd/errors.go` prints them and sets the exit code.
- Wrap `Args` with `usageArgs`, so an argument mistake exits with 2.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | The command failed |
| 2 | Wrong command, flag, or argument |
| 4 | Not signed in |

## Token storage

`internal/credential` keeps the token in the system credential store: macOS
Keychain, Windows Credential Manager, or Linux Secret Service. If that store does
not work, the token goes to `keysy/credentials.json` in the user's configuration
directory, as plain text with mode 0600, and the command must warn the user.
