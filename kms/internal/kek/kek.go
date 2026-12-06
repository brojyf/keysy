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

// Keyring holds the current KEK and, during rotation, the previous KEK.
type Keyring struct {
	current  cipher.AEAD
	previous cipher.AEAD // nil when KEK_PREVIOUS is not set
}

// New builds a Keyring. previous may be nil.
func New(current, previous []byte) (*Keyring, error) {
	k := &Keyring{}
	var err error
	if k.current, err = newAEAD(current); err != nil {
		return nil, fmt.Errorf("KEK: %w", err)
	}
	if previous != nil {
		if k.previous, err = newAEAD(previous); err != nil {
			return nil, fmt.Errorf("KEK_PREVIOUS: %w", err)
		}
	}
	return k, nil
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

// SealDEK encrypts dek with the current KEK. aad binds the result to one secret row.
func (k *Keyring) SealDEK(dek, aad []byte) ([]byte, error) {
	if len(dek) != KeySize {
		return nil, fmt.Errorf("seal DEK: DEK must be %d bytes, got %d", KeySize, len(dek))
	}
	if len(aad) == 0 {
		return nil, errors.New("seal DEK: AAD is required")
	}
	return k.current.Seal(nil, nil, dek, aad), nil
}

// OpenDEK decrypts a sealed DEK. It tries the current KEK, then the previous KEK.
// A wrong KEK, a different AAD, or a changed byte all fail the tag check.
func (k *Keyring) OpenDEK(sealed, aad []byte) ([]byte, error) {
	if len(sealed) != SealedDEKSize {
		return nil, fmt.Errorf("open DEK: sealed DEK must be %d bytes, got %d", SealedDEKSize, len(sealed))
	}
	if len(aad) == 0 {
		return nil, errors.New("open DEK: AAD is required")
	}
	if dek, err := k.current.Open(nil, nil, sealed, aad); err == nil {
		return dek, nil
	}
	if k.previous != nil {
		if dek, err := k.previous.Open(nil, nil, sealed, aad); err == nil {
			return dek, nil
		}
	}
	return nil, errors.New("open DEK: no KEK matches")
}
