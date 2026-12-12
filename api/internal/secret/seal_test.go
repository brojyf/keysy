package secret

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"
)

func open(t *testing.T, dek, ciphertext []byte, additionalData string) ([]byte, error) {
	t.Helper()
	block, err := aes.NewCipher(dek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	return gcm.Open(nil, nil, ciphertext, []byte(additionalData))
}

func TestSealOpensOnlyWithTheSameAAD(t *testing.T) {
	ciphertext, dek, err := seal("postgres://user:pass@host/db", aad("org-1", "secret-1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dek) != dekSize || bytes.Contains(ciphertext, []byte("postgres")) {
		t.Fatalf("dek %d bytes, ciphertext %q", len(dek), ciphertext)
	}
	plaintext, err := open(t, dek, ciphertext, aad("org-1", "secret-1"))
	if err != nil || string(plaintext) != "postgres://user:pass@host/db" {
		t.Fatalf("open = %q, %v", plaintext, err)
	}
	if _, err := open(t, dek, ciphertext, aad("org-1", "secret-2")); err == nil {
		t.Fatal("opened with another secret's AAD")
	}
}

func TestSealUsesANewDEKAndNonceEachTime(t *testing.T) {
	first, firstDEK, _ := seal("same", "a")
	second, secondDEK, _ := seal("same", "a")
	if bytes.Equal(firstDEK, secondDEK) || bytes.Equal(first, second) {
		t.Fatal("two seals of the same value are equal")
	}
}

func TestSealAcceptsAnEmptyValue(t *testing.T) {
	ciphertext, dek, err := seal("", "a")
	if err != nil {
		t.Fatal(err)
	}
	if plaintext, err := open(t, dek, ciphertext, "a"); err != nil || len(plaintext) != 0 {
		t.Fatalf("open = %q, %v", plaintext, err)
	}
}
