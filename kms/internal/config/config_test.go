package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func encode(b byte, n int) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, n))
}

func TestLoadDecodesKEKs(t *testing.T) {
	t.Setenv("KEK", encode(0xA1, 32))
	t.Setenv("KEK_PREVIOUS", encode(0xB2, 32))
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(c.KEK, bytes.Repeat([]byte{0xA1}, 32)) {
		t.Fatal("KEK decoded wrong")
	}
	if !bytes.Equal(c.KEKPrevious, bytes.Repeat([]byte{0xB2}, 32)) {
		t.Fatal("KEK_PREVIOUS decoded wrong")
	}
}

func TestLoadLeavesKEKPreviousNilWhenUnset(t *testing.T) {
	t.Setenv("KEK", encode(0xA1, 32))
	t.Setenv("KEK_PREVIOUS", "")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.KEKPrevious != nil {
		t.Fatal("KEK_PREVIOUS is not nil")
	}
}

func TestLoadRejects(t *testing.T) {
	notBase64 := "not base64!"
	cases := []struct{ name, kek, previous, wantInError string }{
		{"missing KEK", "", "", "KEK is required"},
		{"KEK not base64", notBase64, "", "KEK is not valid base64"},
		{"KEK_PREVIOUS not base64", encode(0xA1, 32), notBase64, "KEK_PREVIOUS is not valid base64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KEK", tc.kek)
			t.Setenv("KEK_PREVIOUS", tc.previous)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.wantInError) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantInError)
			}
			if tc.kek != "" && strings.Contains(err.Error(), tc.kek) {
				t.Fatal("error message contains the KEK value")
			}
		})
	}
}
