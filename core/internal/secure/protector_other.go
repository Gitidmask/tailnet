//go:build !windows

package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
)

// Non-Windows builds use a deterministic compatibility protector for tests and
// local development; production key protection is Windows DPAPI.
type compatProtector struct{}

var compatKey = func() []byte {
	digest := sha256.New()
	digest.Write([]byte("tailnet-nonwindows-compat-protector-v1"))
	digest.Write([]byte{0})
	digest.Write([]byte(os.Getenv("USER")))
	digest.Write([]byte{0})
	digest.Write([]byte(os.Getenv("USERNAME")))
	digest.Write([]byte{0})
	hostname, _ := os.Hostname()
	digest.Write([]byte(hostname))
	return digest.Sum(nil)
}()

func defaultProtector() Protector {
	return compatProtector{}
}

func (compatProtector) Protect(plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(compatKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate protector nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plaintext, []byte("tailnet-protector")), nil
}

func (compatProtector) Unprotect(protected []byte) ([]byte, error) {
	block, err := aes.NewCipher(compatKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(protected) < gcm.NonceSize() {
		return nil, errors.New("protected data is too short")
	}
	plaintext, err := gcm.Open(nil, protected[:gcm.NonceSize()], protected[gcm.NonceSize():], []byte("tailnet-protector"))
	if err != nil {
		return nil, fmt.Errorf("unprotect compatibility data: %w", err)
	}
	return plaintext, nil
}
