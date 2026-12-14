package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
)

const dekSize = 32

// aad binds a ciphertext and its wrapped DEK to one secret row.
func aad(orgID, secretID string) string { return orgID + "/" + secretID }

// seal encrypts a value with a new DEK (AES-256-GCM, random nonce in front, tag after).
// The caller wraps the returned DEK with kms and then clears it.
func seal(value, additionalData string) (ciphertext, dek []byte, err error) {
	dek = make([]byte, dekSize)
	if _, err := rand.Read(dek); err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, nil, err
	}
	return gcm.Seal(nil, nil, []byte(value), []byte(additionalData)), dek, nil
}

func open(ciphertext, dek []byte, additionalData string) ([]byte, error) {
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nil, ciphertext, []byte(additionalData))
}
