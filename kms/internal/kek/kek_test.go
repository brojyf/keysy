package kek

import (
	"bytes"
	"testing"
)

var (
	kekA = bytes.Repeat([]byte{0xA1}, KeySize)
	kekB = bytes.Repeat([]byte{0xB2}, KeySize)
	dek  = bytes.Repeat([]byte{0xD3}, KeySize)
	aad  = []byte("org-1/secret-1")
)

func mustKeyring(t *testing.T, current []byte) *Keyring {
	t.Helper()
	k, err := New(current)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return k
}

func TestSealThenOpenReturnsTheDEK(t *testing.T) {
	k := mustKeyring(t, kekA)
	sealed, err := k.SealDEK(dek, aad)
	if err != nil {
		t.Fatalf("SealDEK: %v", err)
	}
	if len(sealed) != SealedDEKSize {
		t.Fatalf("sealed length = %d, want %d", len(sealed), SealedDEKSize)
	}
	opened, err := k.OpenDEK(sealed, aad)
	if err != nil {
		t.Fatalf("OpenDEK: %v", err)
	}
	if !bytes.Equal(opened, dek) {
		t.Fatal("opened DEK differs from the sealed DEK")
	}
}

func TestSealUsesANewNonceEachTime(t *testing.T) {
	k := mustKeyring(t, kekA)
	first, _ := k.SealDEK(dek, aad)
	second, _ := k.SealDEK(dek, aad)
	if bytes.Equal(first, second) {
		t.Fatal("two seals of the same DEK are equal")
	}
}

func TestOpenFails(t *testing.T) {
	sealed, _ := mustKeyring(t, kekA).SealDEK(dek, aad)
	tampered := bytes.Clone(sealed)
	tampered[20] ^= 1
	cases := []struct {
		name    string
		keyring *Keyring
		sealed  []byte
		aad     []byte
	}{
		{"wrong KEK", mustKeyring(t, kekB), sealed, aad},
		{"other row's AAD", mustKeyring(t, kekA), sealed, []byte("org-2/secret-1")},
		{"tampered byte", mustKeyring(t, kekA), tampered, aad},
		{"wrong length", mustKeyring(t, kekA), sealed[:SealedDEKSize-1], aad},
		{"empty AAD", mustKeyring(t, kekA), sealed, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if opened, err := tc.keyring.OpenDEK(tc.sealed, tc.aad); err == nil || opened != nil {
				t.Fatalf("OpenDEK = (%x, %v), want (nil, error)", opened, err)
			}
		})
	}
}

func TestSealRejectsBadInput(t *testing.T) {
	k := mustKeyring(t, kekA)
	if _, err := k.SealDEK(dek[:KeySize-1], aad); err == nil {
		t.Fatal("31-byte DEK accepted")
	}
	if _, err := k.SealDEK(dek, nil); err == nil {
		t.Fatal("empty AAD accepted")
	}
}

func TestNewRejectsBadKEKLength(t *testing.T) {
	if _, err := New(kekA[:16]); err == nil {
		t.Fatal("16-byte KEK accepted")
	}
}
