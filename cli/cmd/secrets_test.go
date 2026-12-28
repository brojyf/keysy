package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const linked = "{\n  \"orgId\": \"org-2\",\n  \"serviceId\": \"service-3\"\n}\n"

func signedInProject(t *testing.T) *fakeKeysy {
	t.Helper()
	f := newFakeKeysy(t)
	f.orgs = `[{"id":"org-1","name":"Acme"},{"id":"org-2","name":"Be\u001b[31mta"}]`
	f.services = `[{"id":"service-1","name":"web","canRead":true},{"id":"service-2","name":"billing","canRead":false},{"id":"service-3","name":"backend","canRead":true}]`
	f.secrets = map[string]string{"API_KEY": "it is # secret", "PORT": "80"}
	t.Chdir(t.TempDir())
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	return f
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func expectInit(t *testing.T, stdin string, code int, wantOut, wantErr string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := newRootCommand()
	root.SetIn(strings.NewReader(stdin))
	if got := run(root, []string{"init"}, &stdout, &stderr); got != code || stdout.String() != wantOut || !strings.Contains(stderr.String(), wantErr) {
		t.Fatalf("init = %d, stdout %q, stderr %q; want %d, %q, %q", got, stdout.String(), stderr.String(), code, wantOut, wantErr)
	}
}

func TestInit(t *testing.T) {
	f := signedInProject(t)
	expectInit(t, "", exitError, "", "nothing selected")
	expectInit(t, "0\nx\n2\n3\n2\n", exitOK, "Linked this directory to backend in Be[31mta\n", "  1  Acme\n  2  Be[31mta\nOrganization [1-2]: ")
	wantFile(t, ".keysy.json", linked)

	f.orgs, f.services = `[{"id":"org-2","name":"Beta"}]`, `[{"id":"service-1","name":"web","canRead":true},{"id":"service-2","name":"billing","canRead":false}]`
	expectInit(t, "", exitOK, "Linked this directory to web in Beta\n", "")
	f.services = `[{"id":"service-2","name":"billing","canRead":false}]`
	expectInit(t, "", exitError, "", "you cannot read any service in Beta; ask the Owner or an Admin")
	f.orgs = `[]`
	expectInit(t, "", exitError, "", "you have no organizations")
}

func TestLoginShowsTheNextStep(t *testing.T) {
	signedInProject(t)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "Next, run `keysy init`")
	write(t, ".keysy.json", linked)
	var stdout, stderr bytes.Buffer
	if code := run(newRootCommand(), []string{"login"}, &stdout, &stderr); code != exitOK || strings.Contains(stderr.String(), "keysy init") {
		t.Fatalf("login in a linked directory = %d, stderr %q", code, stderr.String())
	}
}

func TestPull(t *testing.T) {
	f := signedInProject(t)
	expect(t, "pull", exitError, "", "run `keysy init` first")
	write(t, ".keysy.json", linked)
	expect(t, "pull", exitOK, "Wrote 2 secrets to .env\n", "")
	wantFile(t, ".env", pullHeader+"API_KEY='it is # secret'\nPORT=80\n")
	if info, err := os.Stat(".env"); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}

	f.secrets = map[string]string{"PORT": "81"}
	expect(t, "pull", exitOK, "Wrote 1 secret to .env\n", "")
	wantFile(t, ".env", pullHeader+"PORT=81\n")

	f.secrets = map[string]string{"BAD": "a\r\nb"}
	expect(t, "pull", exitError, "", "the value of BAD cannot be written")
	wantFile(t, ".env", pullHeader+"PORT=81\n")
	f.secrets = map[string]string{"PORT": "82"}

	write(t, "mine.env", "MINE=1\n")
	expectArgs(t, []string{"pull", "-o", "mine.env"}, exitError, "", "use --force to replace it")
	wantFile(t, "mine.env", "MINE=1\n")
	expectArgs(t, []string{"pull", "-o", "mine.env", "--force"}, exitOK, "Wrote 1 secret to mine.env\n", "")

	f.secretError = "DUPLICATE_KEY"
	expect(t, "pull", exitError, "", "DUPLICATE_KEY message")
	f.secretError, f.secrets = "", nil
	expect(t, "pull", exitError, "", "this service has no secrets")
	wantFile(t, ".env", pullHeader+"PORT=81\n")

	write(t, ".keysy.json", "{}")
	expect(t, "pull", exitError, "", "is not valid")
	write(t, ".keysy.json", strings.Replace(linked, "org-2", "org-1", 1))
	expect(t, "pull", exitError, "", "NOT_FOUND message")
}

func TestPullWarnsWhenGitDoesNotIgnoreTheFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	signedInProject(t)
	write(t, ".keysy.json", linked)
	if output, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	expect(t, "pull", exitOK, "Wrote 2 secrets to .env\n", "Warning: Git does not ignore .env.")
	write(t, ".gitignore", ".env\n")
	if notIgnored(".env") {
		t.Fatal("an ignored file needs no warning")
	}
}

func TestRun(t *testing.T) {
	signedInProject(t)
	write(t, ".keysy.json", linked)
	t.Setenv("PORT", "local")
	t.Setenv("KEPT", "yes")
	if err := os.Mkdir("sub", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sub")
	var gotPath string
	var gotArgs, gotEnv []string
	original := execute
	execute = func(path string, args, env []string) error { gotPath, gotArgs, gotEnv = path, args, env; return nil }
	t.Cleanup(func() { execute = original })

	expectArgs(t, []string{"run", "--", "go", "version", "--flag"}, exitOK, "", "")
	if !filepath.IsAbs(gotPath) || !slices.Equal(gotArgs, []string{"go", "version", "--flag"}) {
		t.Fatalf("path = %q, args = %q", gotPath, gotArgs)
	}
	for _, entry := range []string{"API_KEY=it is # secret", "PORT=80", "KEPT=yes"} {
		if !slices.Contains(gotEnv, entry) {
			t.Errorf("environment has no %q", entry)
		}
	}
	if slices.Contains(gotEnv, "PORT=local") {
		t.Error("the local value was not replaced")
	}
	expectArgs(t, []string{"run", "go", "-v"}, exitOK, "", "")
	if !slices.Equal(gotArgs, []string{"go", "-v"}) {
		t.Fatalf("args without -- = %q", gotArgs)
	}

	gotArgs = nil
	expectArgs(t, []string{"run"}, exitUsage, "", "requires at least 1 arg")
	expectArgs(t, []string{"run", "keysy-no-such-command"}, exitError, "", "not found")
	expect(t, "logout", exitOK, "Signed out\n", "")
	expectArgs(t, []string{"run", "go"}, exitNotSignedIn, "", "not signed in")
	if gotArgs != nil {
		t.Fatal("a failed run started the command")
	}
}
