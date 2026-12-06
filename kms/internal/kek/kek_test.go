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

func mustKeyring(t *testing.T, current, previous []byte) *Keyring {
	t.Helper()
	k, err := New(current, previous)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return k
}

func TestSealThenOpenReturnsTheDEK(t *testing.T) {
	k := mustKeyring(t, kekA, nil)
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
	k := mustKeyring(t, kekA, nil)
	first, _ := k.SealDEK(dek, aad)
	second, _ := k.SealDEK(dek, aad)
	if bytes.Equal(first, second) {
		t.Fatal("two seals of the same DEK are equal")
	}
}

func TestOpenFallsBackToThePreviousKEK(t *testing.T) {
	sealed, _ := mustKeyring(t, kekA, nil).SealDEK(dek, aad)
	opened, err := mustKeyring(t, kekB, kekA).OpenDEK(sealed, aad)
	if err != nil {
		t.Fatalf("OpenDEK: %v", err)
	}
	if !bytes.Equal(opened, dek) {
		t.Fatal("opened DEK differs from the sealed DEK")
	}
}

func TestSealAlwaysUsesTheCurrentKEK(t *testing.T) {
	sealed, _ := mustKeyring(t, kekB, kekA).SealDEK(dek, aad)
	if _, err := mustKeyring(t, kekB, nil).OpenDEK(sealed, aad); err != nil {
		t.Fatalf("current KEK alone cannot open: %v", err)
	}
}

func TestOpenFails(t *testing.T) {
	sealed, _ := mustKeyring(t, kekA, nil).SealDEK(dek, aad)
	tampered := bytes.Clone(sealed)
	tampered[20] ^= 1
	cases := []struct {
		name    string
		keyring *Keyring
		sealed  []byte
		aad     []byte
	}{
		{"wrong KEK", mustKeyring(t, kekB, nil), sealed, aad},
		{"neither KEK matches", mustKeyring(t, kekB, kekB), sealed, aad},
		{"other row's AAD", mustKeyring(t, kekA, nil), sealed, []byte("org-2/secret-1")},
		{"tampered byte", mustKeyring(t, kekA, nil), tampered, aad},
		{"wrong length", mustKeyring(t, kekA, nil), sealed[:SealedDEKSize-1], aad},
		{"empty AAD", mustKeyring(t, kekA, nil), sealed, nil},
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
	k := mustKeyring(t, kekA, nil)
	if _, err := k.SealDEK(dek[:KeySize-1], aad); err == nil {
		t.Fatal("31-byte DEK accepted")
	}
	if _, err := k.SealDEK(dek, nil); err == nil {
		t.Fatal("empty AAD accepted")
	}
}

func TestNewRejectsBadKEKLength(t *testing.T) {
	if _, err := New(kekA[:16], nil); err == nil {
		t.Fatal("16-byte KEK accepted")
	}
	if _, err := New(kekA, kekB[:16]); err == nil {
		t.Fatal("16-byte KEK_PREVIOUS accepted")
	}
}
