package secure

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	EnvelopeFormat    = "tailnet-sealed-v1"
	EnvelopeVersion   = 1
	envelopeAlgorithm = "AES-256-GCM"
)

var (
	ErrInvalidKey        = errors.New("invalid encryption key")
	ErrPlaintextRejected = errors.New("plaintext secret file is not allowed")
	ErrEnvelopeInvalid   = errors.New("invalid encrypted envelope")
	ErrEnvelopeAuth      = errors.New("encrypted envelope authentication failed")
)

type envelope struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	Algorithm  string `json:"algorithm"`
	Purpose    string `json:"purpose"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func Seal(key []byte, purpose, path string, plaintext []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, ErrInvalidKey
	}
	if purpose == "" || strings.TrimSpace(path) == "" {
		return nil, errors.New("seal requires purpose and path")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, envelopeAAD(purpose, path))
	payload, err := json.MarshalIndent(envelope{
		Format:     EnvelopeFormat,
		Version:    EnvelopeVersion,
		Algorithm:  envelopeAlgorithm,
		Purpose:    purpose,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode envelope: %w", err)
	}
	return append(payload, '\n'), nil
}

func Open(key []byte, purpose, path string, sealed []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, ErrInvalidKey
	}
	var parsed envelope
	decoder := json.NewDecoder(bytes.NewReader(sealed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, fmt.Errorf("%w: malformed JSON", ErrEnvelopeInvalid)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data", ErrEnvelopeInvalid)
	}
	if parsed.Format != EnvelopeFormat ||
		parsed.Version != EnvelopeVersion ||
		parsed.Algorithm != envelopeAlgorithm ||
		parsed.Purpose != purpose {
		return nil, fmt.Errorf("%w: metadata mismatch", ErrEnvelopeInvalid)
	}
	nonce, err := base64.StdEncoding.DecodeString(parsed.Nonce)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid nonce", ErrEnvelopeInvalid)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(parsed.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ciphertext", ErrEnvelopeInvalid)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	if len(nonce) != gcm.NonceSize() || len(ciphertext) < gcm.Overhead() {
		return nil, fmt.Errorf("%w: invalid payload size", ErrEnvelopeInvalid)
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, envelopeAAD(purpose, path))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEnvelopeAuth, err)
	}
	return plaintext, nil
}

func IsSealed(data []byte) bool {
	var probe struct {
		Format string `json:"format"`
	}
	return json.Unmarshal(data, &probe) == nil && probe.Format == EnvelopeFormat
}

func envelopeAAD(purpose, path string) []byte {
	return bytes.Join([][]byte{
		[]byte(EnvelopeFormat),
		[]byte(strconv.Itoa(EnvelopeVersion)),
		[]byte(envelopeAlgorithm),
		[]byte(purpose),
		[]byte(canonicalPath(path)),
	}, []byte{0})
}

func canonicalPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err == nil {
		path = absolute
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}
