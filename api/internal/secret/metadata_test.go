package secret

import (
	"strings"
	"testing"
)

func TestSaveRequestMetadata(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change Change
		valid  bool
	}{
		{"note only", Change{Key: "A", Note: value("n")}, true},
		{"clear the note", Change{Key: "A", Note: value("")}, true},
		{"60 characters", Change{Key: "A", Note: value(strings.Repeat("é", 60))}, true},
		{"61 characters", Change{Key: "A", Note: value(strings.Repeat("a", 61))}, false},
		{"date only", Change{Key: "A", ExpiresOn: value("2027-01-02")}, true},
		{"clear the date", Change{Key: "A", ExpiresOn: value("")}, true},
		{"not a date", Change{Key: "A", ExpiresOn: value("2027-02-30")}, false},
		{"year zero", Change{Key: "A", ExpiresOn: value("0000-01-02")}, false},
		{"delete with a note", Change{Key: "A", Delete: true, Note: value("n")}, false},
		{"delete with a date", Change{Key: "A", Delete: true, ExpiresOn: value("")}, false},
	} {
		err := SaveRequest{Folder: "app", Changes: []Change{tc.change}}.validate()
		if (err == nil) != tc.valid {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}
