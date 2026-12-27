//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveCorePathUsesSiblingExecutable(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, coreExecutableName)
	if err := os.WriteFile(corePath, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveCorePath(filepath.Join(dir, "tailnet-core-launcher.exe"))
	if err != nil {
		t.Fatalf("resolveCorePath() = %v", err)
	}
	if got != corePath {
		t.Fatalf("resolveCorePath() = %q, want %q", got, corePath)
	}
}

func TestResolveCorePathRejectsMissingOrDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := resolveCorePath(filepath.Join(dir, "tailnet-core-launcher.exe")); err == nil ||
		!strings.Contains(err.Error(), coreExecutableName) {
		t.Fatalf("missing core error = %v, want mention of %s", err, coreExecutableName)
	}
	if err := os.Mkdir(filepath.Join(dir, coreExecutableName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveCorePath(filepath.Join(dir, "tailnet-core-launcher.exe")); err == nil ||
		!strings.Contains(err.Error(), "directory") {
		t.Fatalf("directory core error = %v, want directory error", err)
	}
}

func TestExitErrorCarriesChildCode(t *testing.T) {
	err := launch(filepath.Join(t.TempDir(), "missing-core.exe"), nil)
	if err == nil {
		t.Fatal("launch(missing) = nil, want error")
	}
	if got := runExitCode(err); got != 1 {
		t.Fatalf("runExitCode(error) = %d, want 1", got)
	}
	if got := runExitCode(exitError{code: 7}); got != 7 {
		t.Fatalf("runExitCode(exitError{7}) = %d, want 7", got)
	}
}

func runExitCode(err error) int {
	var exitState exitError
	if errors.As(err, &exitState) {
		return exitState.code
	}
	return 1
}
