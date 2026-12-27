package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const maxLogBytes int64 = 10 << 20

type rotatingLogFile struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	file     *os.File
	size     int64
	closed   bool
}

func openRotatingLog(path string, maxBytes int64) (*rotatingLogFile, error) {
	if maxBytes <= 0 {
		maxBytes = maxLogBytes
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)

	if info, err := os.Stat(path); err == nil {
		if info.Size() > maxBytes {
			if err := rotateExistingLog(path); err != nil {
				return nil, err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat log file %s: %w", path, err)
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log file %s: %w", path, err)
	}
	_ = file.Chmod(0o600)
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat opened log file %s: %w", path, err)
	}
	return &rotatingLogFile{
		path:     path,
		maxBytes: maxBytes,
		file:     file,
		size:     info.Size(),
	}, nil
}

func rotateExistingLog(path string) error {
	oldPath := path + ".old"
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove old log %s: %w", oldPath, err)
	}
	if err := os.Rename(path, oldPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("rotate log %s to %s: %w", path, oldPath, err)
	}
	return nil
}

func (l *rotatingLogFile) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.file == nil {
		return 0, os.ErrClosed
	}
	if l.size > l.maxBytes {
		if err := l.rotateLocked(); err != nil {
			return 0, err
		}
	}
	written, err := l.file.Write(data)
	l.size += int64(written)
	if err == nil && l.size > l.maxBytes {
		if rotateErr := l.rotateLocked(); rotateErr != nil {
			return written, rotateErr
		}
	}
	return written, err
}

func (l *rotatingLogFile) rotateLocked() error {
	if l.file != nil {
		if err := l.file.Close(); err != nil {
			l.file = nil
			return err
		}
		l.file = nil
	}
	if err := rotateExistingLog(l.path); err != nil {
		file, openErr := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if openErr == nil {
			l.file = file
			if info, statErr := file.Stat(); statErr == nil {
				l.size = info.Size()
			}
		}
		return err
	}
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("reopen log file %s: %w", l.path, err)
	}
	_ = file.Chmod(0o600)
	l.file = file
	l.size = 0
	return nil
}

func (l *rotatingLogFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
