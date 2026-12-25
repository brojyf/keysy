package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/spf13/cobra"
)

func TestExecute(t *testing.T) {
	for _, test := range []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"no arguments", nil, 0, "Use Keysy secrets from the terminal", ""},
		{"help", []string{"--help"}, 0, "Use Keysy secrets from the terminal", ""},
		{"version", []string{"--version"}, 0, "keysy version dev\n", ""},
		{"unknown command", []string{"nope"}, 2, "", "Error: unknown command \"nope\" for \"keysy\"\nRun `keysy --help` for usage.\n"},
		{"completion help", []string{"completion"}, 0, "Generate the autocompletion script for keysy", ""},
		{"unknown shell", []string{"completion", "nope"}, 2, "", "Error: unknown command \"nope\" for \"keysy completion\"\nRun `keysy completion --help` for usage.\n"},
		{"extra completion argument", []string{"completion", "bash", "x"}, 2, "", "Error: unknown command \"x\" for \"keysy completion bash\"\nRun `keysy completion bash --help` for usage.\n"},
		{"unknown flag", []string{"--nope"}, 2, "", "Error: unknown flag: --nope\nRun `keysy --help` for usage.\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Execute(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit code = %d, want %d", code, test.code)
			}
			if !strings.Contains(stdout.String(), test.stdout) || test.stdout == "" && stdout.Len() > 0 {
				t.Errorf("stdout = %q, want %q", stdout.String(), test.stdout)
			}
			if stderr.String() != test.stderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), test.stderr)
			}
		})
	}
}

func TestSubcommandErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		args   []string
		err    error
		code   int
		stderr string
	}{
		{"success", []string{"sub"}, nil, 0, ""},
		{"failure", []string{"sub"}, errors.New("no network"), 1, "Error: no network\n"},
		{"not signed in", []string{"sub"}, fmt.Errorf("read token: %w", credential.ErrNotSignedIn), 4, "Error: read token: not signed in\nRun `keysy login` to sign in.\n"},
		{"unknown flag", []string{"sub", "--nope"}, nil, 2, "Error: unknown flag: --nope\nRun `keysy sub --help` for usage.\n"},
		{"extra argument", []string{"sub", "x"}, nil, 2, "Error: unknown command \"x\" for \"keysy sub\"\nRun `keysy sub --help` for usage.\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newRootCommand()
			root.AddCommand(&cobra.Command{
				Use:  "sub",
				Args: usageArgs(cobra.NoArgs),
				RunE: func(*cobra.Command, []string) error { return test.err },
			})
			var stdout, stderr bytes.Buffer
			if code := run(root, test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit code = %d, want %d", code, test.code)
			}
			if stderr.String() != test.stderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), test.stderr)
			}
			if stdout.Len() > 0 {
				t.Errorf("stdout = %q, want nothing", stdout.String())
			}
		})
	}
}
