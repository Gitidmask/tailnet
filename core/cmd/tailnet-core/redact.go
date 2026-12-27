package main

import (
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

type redactingWriter struct {
	mu      sync.Mutex
	writer  io.Writer
	secrets []string
}

func newRedactingWriter(writer io.Writer, secrets ...string) *redactingWriter {
	filtered := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret != "" {
			filtered = append(filtered, secret)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		return len(filtered[i]) > len(filtered[j])
	})
	return &redactingWriter{writer: writer, secrets: filtered}
}

func (w *redactingWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	text := string(data)
	for _, secret := range w.secrets {
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	if _, err := io.WriteString(w.writer, text); err != nil {
		return 0, err
	}
	return len(data), nil
}

func redactError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	if text == err.Error() {
		return err
	}
	return errors.New(text)
}
