package kek

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
)

const (
	KeySize       = 32
	SealedDEKSize = 12 + KeySize + 16
)

var (
	errOpenFailed  = errors.New("open DEK: authentication failed: wrong KEK, wrong AAD, or changed ciphertext")
	errAADRequired = errors.New("AAD is required")
)

type Keyring struct {
	current cipher.AEAD
}

func New(current []byte) (*Keyring, error) {
	aead, err := newAEAD(current)
	if err != nil {
		return nil, fmt.Errorf("KEK: %w", err)
	}
	return &Keyring{current: aead}, nil
}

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

func (k *Keyring) SealDEK(dek, aad []byte) ([]byte, error) {
	if len(dek) != KeySize {
		return nil, fmt.Errorf("seal DEK: DEK must be %d bytes, got %d", KeySize, len(dek))
	}
	if len(aad) == 0 {
		return nil, fmt.Errorf("seal DEK: %w", errAADRequired)
	}
	return k.current.Seal(nil, nil, dek, aad), nil
}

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
