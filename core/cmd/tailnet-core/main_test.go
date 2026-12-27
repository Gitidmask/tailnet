package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGenerateTokenAndControlTokenPrecedence(t *testing.T) {
	first, err := generateToken()
	if err != nil {
		t.Fatalf("generateToken() = %v", err)
	}
	second, err := generateToken()
	if err != nil {
		t.Fatalf("generateToken() = %v", err)
	}
	if len(first) < 32 || strings.ContainsAny(first, " \t\r\n") {
		t.Fatalf("generated token has invalid shape: %q", first)
	}
	if first == second {
		t.Fatal("generateToken returned duplicate tokens")
	}

	got, err := resolveControlToken("flag-token", "env-token")
	if err != nil || got != "flag-token" {
		t.Fatalf("resolveControlToken(flag,env) = %q, %v", got, err)
	}
	got, err = resolveControlToken("", "env-token")
	if err != nil || got != "env-token" {
		t.Fatalf("resolveControlToken(empty,env) = %q, %v", got, err)
	}
	got, err = resolveControlToken("", "")
	if err != nil || got == "" || got == "flag-token" || got == "env-token" {
		t.Fatalf("resolveControlToken(empty,empty) = %q, %v", got, err)
	}
}

func TestParseFlags(t *testing.T) {
	var stderr bytes.Buffer
	opts, err := parseFlags([]string{
		"--data-dir", "C:\\data",
		"--config", "C:\\data\\custom.json",
		"--control-listen", "127.0.0.1:12345",
		"--control-token", "secret-token",
		"--log-file", "C:\\logs\\core.log",
	}, &stderr)
	if err != nil {
		t.Fatalf("parseFlags() = %v, stderr=%q", err, stderr.String())
	}
	if opts.DataDir != "C:\\data" || opts.ConfigPath != "C:\\data\\custom.json" ||
		opts.ControlListen != "127.0.0.1:12345" || opts.ControlToken != "secret-token" ||
		opts.LogFile != "C:\\logs\\core.log" {
		t.Fatalf("parseFlags() = %+v", opts)
	}

	opts, err = parseFlags(nil, &stderr)
	if err != nil {
		t.Fatalf("parseFlags(default) = %v", err)
	}
	if opts.ControlListen != "127.0.0.1:0" {
		t.Fatalf("default control listen = %q, want 127.0.0.1:0", opts.ControlListen)
	}

	if _, err := parseFlags([]string{"--unknown-flag"}, &stderr); err == nil {
		t.Fatal("parseFlags(unknown) = nil, want error")
	}
}

func TestRunStartsControlEmitsSingleReadyAndShutsDown(t *testing.T) {
	dataDir := t.TempDir()
	const token = "cli-test-token-value"

	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdoutReader.Close()
	var stderr bytes.Buffer

	exitCh := make(chan int, 1)
	go func() {
		code := run([]string{
			"--data-dir", dataDir,
			"--control-listen", "127.0.0.1:0",
			"--control-token", token,
		}, stdoutWriter, &stderr)
		_ = stdoutWriter.Close()
		exitCh <- code
	}()

	reader := bufio.NewReader(stdoutReader)
	type readyLine struct {
		line string
		err  error
	}
	lineCh := make(chan readyLine, 1)
	go func() {
		line, err := reader.ReadString('\n')
		lineCh <- readyLine{line: line, err: err}
	}()
	var line string
	select {
	case got := <-lineCh:
		if got.err != nil {
			t.Fatalf("read READY line = %v", got.err)
		}
		line = got.line
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for TAILNET_READY")
	}
	const prefix = "TAILNET_READY "
	if !strings.HasPrefix(line, prefix) {
		t.Fatalf("first stdout line = %q, want TAILNET_READY prefix", line)
	}
	var ready struct {
		Control string `json:"control"`
		Proxy   string `json:"proxy"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, prefix)), &ready); err != nil {
		t.Fatalf("READY JSON = %v: %q", err, line)
	}
	if ready.Control == "" || !strings.HasPrefix(ready.Control, "127.0.0.1:") {
		t.Fatalf("READY control = %q", ready.Control)
	}
	if ready.Proxy != "127.0.0.1:7891" {
		t.Fatalf("READY proxy = %q, want 127.0.0.1:7891", ready.Proxy)
	}
	if strings.Contains(line, token) {
		t.Fatal("READY line leaked control token")
	}

	req, err := http.NewRequest(http.MethodPost, "http://"+ready.Control+"/api/shutdown", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("shutdown request = %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shutdown status = %d", resp.StatusCode)
	}

	select {
	case code := <-exitCh:
		if code != 0 {
			t.Fatalf("run() exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for run to exit after shutdown")
	}
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read remaining stdout = %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("stdout contained extra output: %q", rest)
	}

	logPath := filepath.Join(dataDir, "tailnet-core.log")
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read default log file: %v", err)
	}
	if len(logData) == 0 {
		t.Fatal("default log file is empty")
	}
	if strings.Contains(string(logData), token) {
		t.Fatalf("log file leaked control token: %q", logData)
	}
	if strings.Contains(string(logData), "TAILNET_READY") {
		t.Fatalf("log file unexpectedly contains READY line: %q", logData)
	}
	if strings.Contains(stderr.String(), token) {
		t.Fatalf("stderr leaked control token: %q", stderr.String())
	}
}

func TestRunFailsWithoutReadyOnInvalidControlListen(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	const token = "must-not-leak-token"
	code := run([]string{
		"--data-dir", dataDir,
		"--control-listen", "0.0.0.0:0",
		"--control-token", token,
	}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("run() exit code = 0, want non-zero")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout on startup failure = %q, want empty", stdout.String())
	}
	if stderr.Len() == 0 {
		t.Fatal("stderr on startup failure is empty")
	}
	if strings.Contains(stderr.String(), token) || strings.Contains(stdout.String(), token) {
		t.Fatal("startup failure output leaked control token")
	}
}
