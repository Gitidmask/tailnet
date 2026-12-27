package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	controlSessionFilename = "control.session.json"
	maxControlSessionBytes = 64 << 10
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

func writeControlSession(path, control, token string) error {
	if strings.TrimSpace(control) == "" || token == "" {
		return errors.New("control session requires control address and token")
	}
	payload, err := json.Marshal(controlSession{Control: control, Token: token})
	if err != nil {
		return fmt.Errorf("encode control session: %w", err)
	}
	payload = append(payload, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create session directory %s: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	tmp, err := os.CreateTemp(dir, ".control-session-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary control session: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return fmt.Errorf("write temporary control session: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary control session: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temporary control session: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace control session %s: %w", path, err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func removeControlSession(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove control session %s: %w", path, err)
	}
	return nil
}

func readControlSession(path string) (controlSession, error) {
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
	var session controlSession
	if err := json.Unmarshal(data, &session); err != nil {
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
