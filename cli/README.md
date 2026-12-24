# Keysy CLI

Go command-line tool built with Cobra. It has no commands yet; `keysy login` is next.

## Develop

```sh
go build -o /tmp/keysy .
/tmp/keysy --help
go test ./...
go vet ./...
```

Set the version of a release with
`-ldflags "-X github.com/brojyf/keysy/cli/cmd.version=1.2.3"`.

## Rules for commands

- Results go to stdout. Errors and warnings go to stderr. Never print a token.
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

`internal/credential` keeps the token in the system credential store: macOS
Keychain, Windows Credential Manager, or Linux Secret Service. If that store does
not work, the token goes to `keysy/credentials.json` in the user's configuration
directory, as plain text with mode 0600, and the command must warn the user.

`Load` reads the file first, because a token is there only when the system store did
not accept it. After a save to the system store, remove the old token from the file.
