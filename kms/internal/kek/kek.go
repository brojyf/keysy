// Package kek seals and opens DEKs with the KEK. It never sees secret values.
package kek

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
)

const (
	// KeySize is the length of a KEK and of a DEK: 32 bytes selects AES-256.
	KeySize = 32
	// SealedDEKSize is nonce (12) + encrypted DEK (32) + tag (16).
	SealedDEKSize = 12 + KeySize + 16
)

var (
	errOpenFailed  = errors.New("open DEK: authentication failed: wrong KEK, wrong AAD, or changed ciphertext")
	errAADRequired = errors.New("AAD is required")
)

// Keyring holds the KEK. KEK rotation (a previous KEK) is issue #404.
type Keyring struct {
	current cipher.AEAD
}

// New builds a Keyring.
func New(current []byte) (*Keyring, error) {
	aead, err := newAEAD(current)
	if err != nil {
		return nil, fmt.Errorf("KEK: %w", err)
	}
	return &Keyring{current: aead}, nil
}

// newAEAD returns AES-256-GCM that makes a random 12-byte nonce
// and puts it in front of the ciphertext.
func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// SealDEK encrypts dek with the KEK. aad binds the result to one secret row.
func (k *Keyring) SealDEK(dek, aad []byte) ([]byte, error) {
	if len(dek) != KeySize {
		return nil, fmt.Errorf("seal DEK: DEK must be %d bytes, got %d", KeySize, len(dek))
	}
	if len(aad) == 0 {
		return nil, fmt.Errorf("seal DEK: %w", errAADRequired)
	}
	return k.current.Seal(nil, nil, dek, aad), nil
}

// OpenDEK decrypts a sealed DEK.
// Authentication failures can result from a wrong KEK, AAD, or ciphertext.
func (k *Keyring) OpenDEK(sealed, aad []byte) ([]byte, error) {
	if len(sealed) != SealedDEKSize {
		return nil, fmt.Errorf("open DEK: sealed DEK must be %d bytes, got %d", SealedDEKSize, len(sealed))
	}
	if len(aad) == 0 {
		return nil, fmt.Errorf("open DEK: %w", errAADRequired)
	}
	dek, err := k.current.Open(nil, nil, sealed, aad)
	if err != nil {
		return nil, errOpenFailed
	}
	return dek, nil
}
