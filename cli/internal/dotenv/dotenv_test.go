package dotenv

import (
	"strings"
	"testing"
)

func TestFormat(t *testing.T) {
	for _, test := range []struct{ name, value, want string }{
		{"empty", "", ""},
		{"plain", "postgres://user:p@db:5432/app", "postgres://user:p@db:5432/app"},
		{"space and hash", "a #b", "'a #b'"},
		{"variable", "pa$HOME", "'pa$HOME'"},
		{"double quotes", `{"a":"b"}`, `'{"a":"b"}'`},
		{"backslash", `C:\new`, `'C:\new'`},
		{"multiple lines", "-----BEGIN-----\nabc\n", "'-----BEGIN-----\nabc\n'"},
		{"single quote", "it's", `"it's"`},
	} {
		got, err := Format(map[string]string{"KEY": test.value})
		if err != nil || got != "KEY="+test.want+"\n" {
			t.Errorf("%s: %q, %v; want %q", test.name, got, err, test.want)
		}
	}
	for _, value := range []string{`it's $5`, `it's "x"`, `ends with space \`, `two \\ backslashes`, "line\r\nline", "nul \x00"} {
		if got, err := Format(map[string]string{"KEY": value}); err == nil || got != "" || strings.Contains(err.Error(), value) {
			t.Errorf("%q: %q, %v; want an error without the value", value, got, err)
		}
	}
	if got, _ := Format(map[string]string{"B": "2", "A": "1"}); got != "A=1\nB=2\n" {
		t.Errorf("order: %q", got)
	}
}
