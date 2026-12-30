package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gitidmask/tailnet/core/internal/secure"
)

const (
	controlSessionFilename = "control.session.json"
	maxControlSessionBytes = 64 << 10
	controlSessionPurpose  = "control-session"
)

type controlSession struct {
	Control        string `json:"control"`
	Address        string `json:"address,omitempty"`
	Token          string `json:"token"`
	ControlToken   string `json:"controlToken,omitempty"`
	ControlAddress string `json:"controlAddress,omitempty"`
}

func controlSessionPath(dataDir string) string {
	return filepath.Join(dataDir, controlSessionFilename)
}

func writeControlSession(path string, vault *secure.Vault, control, token string) error {
	if strings.TrimSpace(control) == "" || token == "" {
		return errors.New("control session requires control address and token")
	}
	if vault == nil {
		return errors.New("control session vault is required")
	}
	payload, err := json.Marshal(controlSession{Control: control, Token: token})
	if err != nil {
		return fmt.Errorf("encode control session: %w", err)
	}
	payload = append(payload, '\n')
	sealed, err := vault.Seal(controlSessionPurpose, path, payload)
	if err != nil {
		return fmt.Errorf("encrypt control session: %w", err)
	}
	if err := secure.WriteFileAtomic(path, sealed, 0o600); err != nil {
		return fmt.Errorf("save control session %s: %w", path, err)
	}
	return nil
}

func removeControlSession(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove control session %s: %w", path, err)
	}
	return nil
}

func readControlSession(path string, vault *secure.Vault) (controlSession, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return controlSession{}, fmt.Errorf("control session not found at %s; start tailnet-core first", path)
		}
		return controlSession{}, fmt.Errorf("read control session %s: %w", path, err)
	}
	if len(data) > maxControlSessionBytes {
		return controlSession{}, fmt.Errorf("invalid control session file %s: too large", path)
	}
	if vault == nil {
		return controlSession{}, errors.New("invalid control session: vault is unavailable")
	}
	if !secure.IsSealed(data) {
		return controlSession{}, fmt.Errorf("invalid control session file %s: plaintext or malformed session rejected", path)
	}
	plaintext, err := vault.Open(controlSessionPurpose, path, data)
	if err != nil {
		return controlSession{}, fmt.Errorf("invalid control session file %s: authentication failed", path)
	}
	if len(plaintext) > maxControlSessionBytes {
		return controlSession{}, fmt.Errorf("invalid control session file %s: too large", path)
	}
	var session controlSession
	decoder := json.NewDecoder(bytes.NewReader(plaintext))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&session); err != nil {
		return controlSession{}, fmt.Errorf("invalid control session file %s: malformed JSON", path)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return controlSession{}, fmt.Errorf("invalid control session file %s: malformed JSON", path)
	}
	if strings.TrimSpace(session.Control) == "" {
		switch {
		case strings.TrimSpace(session.ControlAddress) != "":
			session.Control = session.ControlAddress
		case strings.TrimSpace(session.Address) != "":
			session.Control = session.Address
		}
	}
	if session.Token == "" {
		session.Token = session.ControlToken
	}
	session.Control = strings.TrimSpace(session.Control)
	if session.Control == "" || session.Token == "" {
		return controlSession{}, fmt.Errorf("invalid control session file %s: missing control address or token", path)
	}
	return session, nil
}
