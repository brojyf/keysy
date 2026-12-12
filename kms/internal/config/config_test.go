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

func TestLoadDecodesKEK(t *testing.T) {
	t.Setenv("KEK", encode(0xA1, 32))
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(c.KEK, bytes.Repeat([]byte{0xA1}, 32)) {
		t.Fatal("KEK decoded wrong")
	}
}

func TestLoadRejects(t *testing.T) {
	notBase64 := "not base64!"
	cases := []struct{ name, kek, wantInError string }{
		{"missing KEK", "", "KEK is required"},
		{"KEK not base64", notBase64, "KEK is not valid base64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KEK", tc.kek)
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
