package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const lockFileName = "tailnet-core.lock"

var processLocks = struct {
	sync.Mutex
	held map[string]struct{}
}{
	held: make(map[string]struct{}),
}

type Lock struct {
	mu     sync.Mutex
	file   *os.File
	path   string
	key    string
	closed bool
}

func Acquire(stateDir string) (*Lock, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, fmt.Errorf("state directory is required for the instance lock")
	}
	dir, err := filepath.Abs(stateDir)
	if err != nil {
		return nil, fmt.Errorf("resolve state directory %s: %w", stateDir, err)
	}
	dir = filepath.Clean(dir)
	if info, statErr := os.Stat(dir); errors.Is(statErr, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create state directory %s: %w", dir, err)
		}
		_ = os.Chmod(dir, 0o700)
	} else if statErr != nil {
		return nil, fmt.Errorf("stat state directory %s: %w", dir, statErr)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("state directory %s is not a directory", dir)
	}
	lockPath := filepath.Join(dir, lockFileName)
	key := lockKey(lockPath)

	processLocks.Lock()
	if _, exists := processLocks.held[key]; exists {
		processLocks.Unlock()
		return nil, alreadyRunningError(dir, lockPath)
	}
	processLocks.held[key] = struct{}{}
	processLocks.Unlock()

	releaseProcessLock := func() {
		processLocks.Lock()
		delete(processLocks.held, key)
		processLocks.Unlock()
	}

	_, lockStatErr := os.Stat(lockPath)
	lockExisted := lockStatErr == nil
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		releaseProcessLock()
		return nil, fmt.Errorf("open instance lock %s: %w", lockPath, err)
	}
	if !lockExisted {
		_ = file.Chmod(0o600)
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		releaseProcessLock()
		return nil, fmt.Errorf("%w: %v", alreadyRunningError(dir, lockPath), err)
	}
	_ = os.Chmod(dir, 0o700)
	_ = file.Chmod(0o600)
	return &Lock{
		file: file,
		path: lockPath,
		key:  key,
	}, nil
}

func alreadyRunningError(dir, lockPath string) error {
	return fmt.Errorf("tailnet-core is already running for state directory %s (lock %s)", dir, lockPath)
}

func lockKey(path string) string {
	cleaned := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func (l *Lock) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

func (l *Lock) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	unlockErr := unlockFile(l.file)
	closeErr := l.file.Close()
	processLocks.Lock()
	delete(processLocks.held, l.key)
	processLocks.Unlock()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
