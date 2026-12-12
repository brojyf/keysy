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
	t.Setenv("KMS_INTERNAL_KEY", "internal-key")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(c.KEK, bytes.Repeat([]byte{0xA1}, 32)) {
		t.Fatal("KEK decoded wrong")
	}
	if c.InternalKey != "internal-key" {
		t.Fatal("KMS_INTERNAL_KEY read wrong")
	}
}

func TestLoadRejects(t *testing.T) {
	notBase64 := "not base64!"
	cases := []struct{ name, kek, internalKey, wantInError string }{
		{"missing KEK", "", "internal-key", "KEK is required"},
		{"KEK not base64", notBase64, "internal-key", "KEK is not valid base64"},
		{"missing KMS_INTERNAL_KEY", encode(0xA1, 32), " ", "KMS_INTERNAL_KEY is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KEK", tc.kek)
			t.Setenv("KMS_INTERNAL_KEY", tc.internalKey)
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
