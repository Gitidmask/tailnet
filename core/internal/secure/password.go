package secure

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"
)

var ErrWeakPassword = errors.New("administrator password must be 8 to 256 bytes and not blank")

type Argon2Params struct {
	Time    uint32
	Memory  uint32
	Threads uint8
	KeyLen  uint32
	SaltLen uint32
}

func DefaultArgon2Params() Argon2Params {
	return Argon2Params{
		Time:    3,
		Memory:  64 * 1024,
		Threads: 4,
		KeyLen:  32,
		SaltLen: 16,
	}
}

type PasswordHash struct {
	Algorithm string `json:"algorithm"`
	Time      uint32 `json:"time"`
	Memory    uint32 `json:"memory"`
	Threads   uint8  `json:"threads"`
	KeyLen    uint32 `json:"keyLen"`
	Salt      string `json:"salt"`
	Hash      string `json:"hash"`
}

func ValidateAdminPassword(password string) error {
	if len(password) < 8 || len(password) > 256 || strings.TrimSpace(password) == "" {
		return ErrWeakPassword
	}
	return nil
}

func HashPassword(password string, params Argon2Params, random io.Reader) (PasswordHash, error) {
	if err := ValidateAdminPassword(password); err != nil {
		return PasswordHash{}, err
	}
	if err := validateArgon2Params(params); err != nil {
		return PasswordHash{}, err
	}
	if random == nil {
		random = rand.Reader
	}
	salt := make([]byte, params.SaltLen)
	if _, err := io.ReadFull(random, salt); err != nil {
		return PasswordHash{}, fmt.Errorf("generate password salt: %w", err)
	}
	derived := argon2.IDKey([]byte(password), salt, params.Time, params.Memory, params.Threads, params.KeyLen)
	return PasswordHash{
		Algorithm: "argon2id",
		Time:      params.Time,
		Memory:    params.Memory,
		Threads:   params.Threads,
		KeyLen:    params.KeyLen,
		Salt:      base64.RawStdEncoding.EncodeToString(salt),
		Hash:      base64.RawStdEncoding.EncodeToString(derived),
	}, nil
}

func VerifyPassword(password string, hash PasswordHash) (bool, error) {
	if hash.Algorithm != "argon2id" {
		return false, errors.New("unsupported password hash algorithm")
	}
	params := Argon2Params{
		Time:    hash.Time,
		Memory:  hash.Memory,
		Threads: hash.Threads,
		KeyLen:  hash.KeyLen,
		SaltLen: uint32(len(hash.Salt)),
	}
	if err := validateArgon2Params(params); err != nil {
		return false, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(hash.Salt)
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return false, errors.New("invalid password salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(hash.Hash)
	if err != nil || uint32(len(expected)) != hash.KeyLen {
		return false, errors.New("invalid password hash")
	}
	derived := argon2.IDKey([]byte(password), salt, hash.Time, hash.Memory, hash.Threads, hash.KeyLen)
	return subtle.ConstantTimeCompare(derived, expected) == 1, nil
}

func ValidatePasswordHash(hash PasswordHash) error {
	if hash.Algorithm != "argon2id" {
		return errors.New("unsupported password hash algorithm")
	}
	params := Argon2Params{
		Time:    hash.Time,
		Memory:  hash.Memory,
		Threads: hash.Threads,
		KeyLen:  hash.KeyLen,
		SaltLen: uint32(len(hash.Salt)),
	}
	if err := validateArgon2Params(params); err != nil {
		return err
	}
	salt, err := base64.RawStdEncoding.DecodeString(hash.Salt)
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return errors.New("invalid password salt")
	}
	derived, err := base64.RawStdEncoding.DecodeString(hash.Hash)
	if err != nil || uint32(len(derived)) != hash.KeyLen {
		return errors.New("invalid password hash")
	}
	return nil
}

func validateArgon2Params(params Argon2Params) error {
	if params.Time < 1 || params.Time > 10 {
		return errors.New("invalid Argon2 time parameter")
	}
	if params.Memory < 8*1024 || params.Memory > 512*1024 {
		return errors.New("invalid Argon2 memory parameter")
	}
	if params.Threads < 1 || params.Threads > 16 {
		return errors.New("invalid Argon2 threads parameter")
	}
	if params.KeyLen < 16 || params.KeyLen > 64 {
		return errors.New("invalid Argon2 key length")
	}
	if params.SaltLen < 16 || params.SaltLen > 64 {
		return errors.New("invalid Argon2 salt length")
	}
	return nil
}
