package instance

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestP1LockAcquireReleaseAndSameProcessContention(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatalf("Acquire(first) = %v", err)
	}
	t.Cleanup(func() { _ = first.Close() })

	if _, err := Acquire(dir); err == nil {
		t.Fatal("Acquire(second) = nil, want contention error")
	} else if !strings.Contains(strings.ToLower(err.Error()), "already") &&
		!strings.Contains(strings.ToLower(err.Error()), "lock") {
		t.Fatalf("contention error is unclear: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close(first) = %v", err)
	}
	reopened, err := Acquire(dir)
	if err != nil {
		t.Fatalf("Acquire(after release) = %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("Close(reopened) = %v", err)
	}
}

func TestP1LockRejectsSecondProcess(t *testing.T) {
	dir := t.TempDir()
	lock, err := Acquire(dir)
	if err != nil {
		t.Fatalf("Acquire() = %v", err)
	}

	runHelper := func() (string, error) {
		command := exec.Command(os.Args[0], "-test.run=^TestP1LockHelperProcess$")
		command.Env = append(os.Environ(),
			"TAILNET_LOCK_HELPER=1",
			"TAILNET_LOCK_DIR="+dir,
		)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		err := command.Run()
		return stderr.String(), err
	}

	stderr, err := runHelper()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("helper while lock held: err=%v stderr=%q, want nonzero exit", err, stderr)
	}
	message := strings.ToLower(stderr)
	if !strings.Contains(message, "already") && !strings.Contains(message, "lock") {
		t.Fatalf("helper error is unclear: %q", stderr)
	}

	if err := lock.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if stderr, err := runHelper(); err != nil {
		t.Fatalf("helper after release: %v, stderr=%q", err, stderr)
	}
}

func TestP1LockHelperProcess(t *testing.T) {
	if os.Getenv("TAILNET_LOCK_HELPER") != "1" {
		return
	}
	lock, err := Acquire(os.Getenv("TAILNET_LOCK_DIR"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := lock.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
	os.Exit(0)
}
