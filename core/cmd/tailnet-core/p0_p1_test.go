package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"
)

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type coreProcess struct {
	stdout     *bufio.Reader
	stdoutFile *os.File
	stderr     *safeBuffer
	exitCh     chan int
}

type readyPayload struct {
	Control string `json:"control"`
	Proxy   string `json:"proxy"`
}

type readyRead struct {
	line string
	err  error
}

func launchCore(t *testing.T, args ...string) *coreProcess {
	t.Helper()
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := &safeBuffer{}
	exitCh := make(chan int, 1)
	go func() {
		code := run(args, stdoutWriter, stderr)
		_ = stdoutWriter.Close()
		exitCh <- code
	}()
	proc := &coreProcess{
		stdout:     bufio.NewReader(stdoutReader),
		stdoutFile: stdoutReader,
		stderr:     stderr,
		exitCh:     exitCh,
	}
	t.Cleanup(func() { _ = stdoutReader.Close() })
	return proc
}

func waitReady(t *testing.T, proc *coreProcess, timeout time.Duration) readyPayload {
	t.Helper()
	lineCh := make(chan readyRead, 1)
	go func() {
		line, err := proc.stdout.ReadString('\n')
		lineCh <- readyRead{line: line, err: err}
	}()
	select {
	case got := <-lineCh:
		if got.err != nil {
			t.Fatalf("read TAILNET_READY line = %v; stderr=%q", got.err, proc.stderr.String())
		}
		ready, err := parseReadyLine(got.line)
		if err != nil {
			t.Fatalf("parse READY line %q: %v", got.line, err)
		}
		return ready
	case code := <-proc.exitCh:
		t.Fatalf("core exited before READY with code %d; stderr=%q", code, proc.stderr.String())
	case <-time.After(timeout):
		_ = proc.stdoutFile.Close()
		t.Fatalf("timed out waiting for TAILNET_READY; stderr=%q", proc.stderr.String())
	}
	return readyPayload{}
}

func parseReadyLine(line string) (readyPayload, error) {
	const prefix = "TAILNET_READY "
	if !strings.HasPrefix(line, prefix) {
		return readyPayload{}, io.ErrUnexpectedEOF
	}
	var ready readyPayload
	err := json.Unmarshal([]byte(strings.TrimPrefix(line, prefix)), &ready)
	return ready, err
}

func waitExit(t *testing.T, proc *coreProcess, timeout time.Duration) int {
	t.Helper()
	select {
	case code := <-proc.exitCh:
		return code
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for core exit; stderr=%q", proc.stderr.String())
		return -1
	}
}

func shutdownCore(address, token string) error {
	req, err := http.NewRequest(http.MethodPost, "http://"+address+"/api/shutdown", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func runCoreAndShutdown(t *testing.T, args []string, token string) {
	t.Helper()
	proc := launchCore(t, args...)
	ready := waitReady(t, proc, 5*time.Second)
	if err := shutdownCore(ready.Control, token); err != nil {
		t.Fatalf("shutdown request = %v; stderr=%q", err, proc.stderr.String())
	}
	if code := waitExit(t, proc, 5*time.Second); code != 0 {
		t.Fatalf("core exit code = %d, want 0; stderr=%q", code, proc.stderr.String())
	}
}

func TestP1SecondInstanceIsRejectedWithoutModifyingState(t *testing.T) {
	dataDir := t.TempDir()
	stateDir := filepath.Join(dataDir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(stateDir, "tailnet.state")
	if err := os.WriteFile(sentinelPath, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}

	const firstToken = "first-instance-token"
	const secondToken = "second-instance-token"
	first := launchCore(t,
		"--data-dir", dataDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", firstToken,
	)
	firstReady := waitReady(t, first, 5*time.Second)
	firstStopped := false
	stopFirst := func() {
		if firstStopped {
			return
		}
		firstStopped = true
		_ = shutdownCore(firstReady.Control, firstToken)
		select {
		case <-first.exitCh:
		case <-time.After(3 * time.Second):
		}
	}
	t.Cleanup(stopFirst)

	second := launchCore(t,
		"--data-dir", dataDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", secondToken,
	)
	secondLine := make(chan readyRead, 1)
	go func() {
		line, err := second.stdout.ReadString('\n')
		secondLine <- readyRead{line: line, err: err}
	}()

	var secondCode *int
	select {
	case got := <-secondLine:
		if got.err == nil && strings.HasPrefix(got.line, "TAILNET_READY ") {
			if ready, parseErr := parseReadyLine(got.line); parseErr == nil {
				_ = shutdownCore(ready.Control, secondToken)
			}
			select {
			case <-second.exitCh:
			case <-time.After(3 * time.Second):
			}
			t.Fatalf("second instance started and emitted READY: %q", got.line)
		}
		code := waitExit(t, second, 3*time.Second)
		secondCode = &code
	case code := <-second.exitCh:
		secondCode = &code
	case <-time.After(3 * time.Second):
		select {
		case got := <-secondLine:
			if got.err == nil && strings.HasPrefix(got.line, "TAILNET_READY ") {
				if ready, parseErr := parseReadyLine(got.line); parseErr == nil {
					_ = shutdownCore(ready.Control, secondToken)
				}
			}
		default:
		}
		t.Fatalf("second instance did not exit; stderr=%q", second.stderr.String())
	}
	if secondCode == nil || *secondCode == 0 {
		t.Fatalf("second instance exit code = %v, want nonzero; stderr=%q", secondCode, second.stderr.String())
	}
	message := strings.ToLower(second.stderr.String())
	if !strings.Contains(message, "lock") && !strings.Contains(message, "already") {
		t.Fatalf("second instance error is not clear: %q", second.stderr.String())
	}
	if strings.Contains(second.stderr.String(), firstToken) || strings.Contains(second.stderr.String(), secondToken) {
		t.Fatalf("second instance error leaked control token: %q", second.stderr.String())
	}
	sentinel, err := os.ReadFile(sentinelPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(sentinel) != "keep-me" {
		t.Fatalf("existing state was modified: %q", sentinel)
	}
	stopFirst()
}

func TestP1LogRotatesWhenOverTenMiB(t *testing.T) {
	dataDir := t.TempDir()
	logPath := filepath.Join(dataDir, "tailnet-core.log")
	payload := bytes.Repeat([]byte("A"), (10<<20)+128)
	if err := os.WriteFile(logPath, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath+".old", []byte("old-generation"), 0o600); err != nil {
		t.Fatal(err)
	}

	runCoreAndShutdown(t, []string{
		"--data-dir", dataDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", "log-rotation-token",
	}, "log-rotation-token")

	oldInfo, err := os.Stat(logPath + ".old")
	if err != nil {
		t.Fatalf("stat rotated log: %v", err)
	}
	if oldInfo.Size() <= 10<<20 {
		t.Fatalf("rotated log size = %d, want > 10 MiB", oldInfo.Size())
	}
	currentInfo, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat active log: %v", err)
	}
	if currentInfo.Size() > 10<<20 {
		t.Fatalf("active log size = %d, want <= 10 MiB after rotation", currentInfo.Size())
	}
	current, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(current, []byte("tailnet-core")) {
		t.Fatalf("active log does not contain startup logs: %q", current)
	}
}

func TestP1MemoryLimitDefaultAndEnvOverride(t *testing.T) {
	original := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(original) })

	debug.SetMemoryLimit(math.MaxInt64)
	t.Setenv("GOMEMLIMIT", "")
	defaultDir := t.TempDir()
	runCoreAndShutdown(t, []string{
		"--data-dir", defaultDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", "memory-default-token",
	}, "memory-default-token")
	if got := debug.SetMemoryLimit(-1); got != 512<<20 {
		t.Fatalf("memory limit = %d, want %d (512 MiB) when GOMEMLIMIT unset", got, int64(512<<20))
	}
	logData, err := os.ReadFile(filepath.Join(defaultDir, "tailnet-core.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(string(logData)), "gomemlimit") &&
		!strings.Contains(strings.ToLower(string(logData)), "memory limit") {
		t.Fatalf("log does not explain memory limit: %q", logData)
	}

	const sentinelLimit = int64(300 << 20)
	debug.SetMemoryLimit(sentinelLimit)
	t.Setenv("GOMEMLIMIT", "1GiB")
	overrideDir := t.TempDir()
	runCoreAndShutdown(t, []string{
		"--data-dir", overrideDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", "memory-override-token",
	}, "memory-override-token")
	if got := debug.SetMemoryLimit(-1); got != sentinelLimit {
		t.Fatalf("memory limit = %d, want existing %d when GOMEMLIMIT is set", got, sentinelLimit)
	}
}

func TestP1RunLogsDoNotContainSecrets(t *testing.T) {
	dataDir := t.TempDir()
	const token = "secret-control-token-123"
	const authKey = "tskey-secret-auth-456"
	const filePassword = "secret-password-file-789"
	if err := os.WriteFile(filepath.Join(dataDir, "auth.txt"), []byte(filePassword+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rawConfig := `{
		"interfaceName":"",
		"authKey":"` + authKey + `",
		"proxyAuth":{"username":"alice","passwordFile":"auth.txt"}
	}`
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(rawConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	proc := launchCore(t,
		"--data-dir", dataDir,
		"--control-listen", "127.0.0.1:0",
		"--control-token", token,
	)
	ready := waitReady(t, proc, 5*time.Second)
	if err := shutdownCore(ready.Control, token); err != nil {
		t.Fatal(err)
	}
	if code := waitExit(t, proc, 5*time.Second); code != 0 {
		t.Fatalf("exit code = %d; stderr=%q", code, proc.stderr.String())
	}
	logData, err := os.ReadFile(filepath.Join(dataDir, "tailnet-core.log"))
	if err != nil {
		t.Fatal(err)
	}
	combined := string(logData) + "\n" + proc.stderr.String()
	for _, secret := range []string{token, authKey, filePassword} {
		if strings.Contains(combined, secret) {
			t.Fatalf("logs leaked secret %q: %q", secret, combined)
		}
	}
}
