package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/control"
	"github.com/Gitidmask/tailnet/core/internal/secure"
)

const (
	cliControlTimeout       = 10 * time.Second
	maxControlResponseBytes = 8 << 20
)

type controlCLIOptions struct {
	DataDir string
}

func isControlCLICommand(name string) bool {
	return name == "status" || name == "logout"
}

func runControlCLI(command string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseControlCLIOptions(command, args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "tailnet-core %s: %v\n", command, err)
		return 2
	}
	if err := executeControlCLI(command, opts, stdin, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "tailnet-core: %v\n", err)
		return 1
	}
	return 0
}

func parseControlCLIOptions(command string, args []string) (controlCLIOptions, error) {
	var opts controlCLIOptions
	flags := flag.NewFlagSet("tailnet-core "+command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.DataDir, "data-dir", "", "data directory override")
	if err := flags.Parse(args); err != nil {
		return controlCLIOptions{}, err
	}
	if flags.NArg() != 0 {
		return controlCLIOptions{}, errors.New("unexpected arguments")
	}
	return opts, nil
}

func executeControlCLI(command string, opts controlCLIOptions, stdin io.Reader, stdout, stderr io.Writer) (retErr error) {
	dataDir, err := config.ResolveDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	vault, err := secure.OpenVault(dataDir, nil)
	if err != nil {
		return err
	}
	session, err := readControlSession(controlSessionPath(dataDir), vault)
	if err != nil {
		return err
	}
	secrets := []string{session.Token}
	defer func() {
		if retErr != nil {
			retErr = redactError(retErr, secrets)
		}
	}()
	adminToken := ""
	if command == "logout" {
		password, err := readAdminPassword(stdin, stderr)
		if err != nil {
			return err
		}
		adminToken, err = unlockAdminCLI(session, password)
		if err != nil {
			return err
		}
		secrets = append(secrets, adminToken)
	}
	return executeControlRequest(command, session, adminToken, stdout)
}

func readAdminPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	if stdin == nil {
		return "", errors.New("administrator password is required on stdin")
	}
	if file, ok := stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		_, _ = io.WriteString(stderr, "Administrator password: ")
		raw, err := term.ReadPassword(int(file.Fd()))
		_, _ = io.WriteString(stderr, "\n")
		if err != nil {
			return "", fmt.Errorf("read administrator password: %w", err)
		}
		password := strings.TrimRight(string(raw), "\r\n")
		if password == "" {
			return "", errors.New("administrator password is required on stdin")
		}
		return password, nil
	}
	reader := bufio.NewReader(io.LimitReader(stdin, 1024))
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read administrator password: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		return "", errors.New("administrator password is required on stdin")
	}
	return password, nil
}

func unlockAdminCLI(session controlSession, password string) (string, error) {
	baseURL, err := controlSessionURL(session.Control)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(struct {
		Password string `json:"password"`
	}{Password: password})
	if err != nil {
		return "", fmt.Errorf("encode administrator unlock request: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, baseURL+"/api/admin/unlock", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build administrator unlock request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+session.Token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	client := newControlCLIClient()
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("control session is stale or unreachable: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxControlResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("read administrator unlock response: %w", err)
	}
	if len(body) > maxControlResponseBytes {
		return "", errors.New("administrator unlock response is too large")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("administrator unlock failed: %s", controlAPIErrorMessage(response.StatusCode, body))
	}
	var decoded struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil || strings.TrimSpace(decoded.Token) == "" {
		return "", errors.New("administrator unlock response is invalid")
	}
	return decoded.Token, nil
}

func executeControlRequest(command string, session controlSession, adminToken string, stdout io.Writer) error {
	baseURL, err := controlSessionURL(session.Control)
	if err != nil {
		return err
	}
	method := http.MethodGet
	path := "/api/status"
	switch command {
	case "status":
	case "logout":
		method = http.MethodPost
		path = "/api/logout"
	default:
		return fmt.Errorf("unknown control command %q", command)
	}
	request, err := http.NewRequest(method, baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("build control API request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+session.Token)
	request.Header.Set("Accept", "application/json")
	if adminToken != "" {
		request.Header.Set(control.AdminTokenHeader, adminToken)
	}

	client := newControlCLIClient()
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("control session is stale or unreachable: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxControlResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read control API response: %w", err)
	}
	if len(body) > maxControlResponseBytes {
		return errors.New("control API response is too large")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		message := controlAPIErrorMessage(response.StatusCode, body)
		if response.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("control session is expired or unauthorized: %s", message)
		}
		if response.StatusCode == http.StatusForbidden {
			return fmt.Errorf("administrator authorization failed: %s", message)
		}
		return fmt.Errorf("control API returned HTTP %d: %s", response.StatusCode, message)
	}
	output, err := redactControlJSON(body, session.Token)
	if err != nil {
		return err
	}
	if len(output) > 0 && output[len(output)-1] != '\n' {
		output = append(output, '\n')
	}
	if _, err := stdout.Write(output); err != nil {
		return fmt.Errorf("write control API response: %w", err)
	}
	return nil
}

func newControlCLIClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
		Timeout: cliControlTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func controlSessionURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("control session has no control address")
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil {
		return "", errors.New("control session has invalid control address")
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
	default:
		return "", errors.New("control session address must be loopback")
	}
	parsed.Path = ""
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func controlAPIErrorMessage(statusCode int, body []byte) string {
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if message := strings.TrimSpace(payload.Error); message != "" {
			return message
		}
	}
	if message := http.StatusText(statusCode); message != "" {
		return message
	}
	return fmt.Sprintf("HTTP %d", statusCode)
}

func redactControlJSON(data []byte, token string) ([]byte, error) {
	if !json.Valid(data) {
		return nil, errors.New("control API returned invalid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, errors.New("control API returned invalid JSON")
	}
	redacted, changed := redactJSONValue(value, token)
	if !changed {
		return data, nil
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return nil, fmt.Errorf("encode control API response: %w", err)
	}
	return encoded, nil
}

func redactJSONValue(value any, token string) (any, bool) {
	switch typed := value.(type) {
	case string:
		if token != "" && strings.Contains(typed, token) {
			return strings.ReplaceAll(typed, token, "[redacted]"), true
		}
		return typed, false
	case []any:
		changed := false
		for i, item := range typed {
			redacted, itemChanged := redactJSONValue(item, token)
			if itemChanged {
				typed[i] = redacted
				changed = true
			}
		}
		return typed, changed
	case map[string]any:
		changed := false
		for key, item := range typed {
			if isSensitiveControlKey(key) {
				switch typedItem := item.(type) {
				case string:
					if typedItem != "" {
						typed[key] = "[redacted]"
						changed = true
					}
				case nil:
				default:
					typed[key] = "[redacted]"
					changed = true
				}
				continue
			}
			redacted, itemChanged := redactJSONValue(item, token)
			if itemChanged {
				typed[key] = redacted
				changed = true
			}
		}
		return typed, changed
	default:
		return typed, false
	}
}

func isSensitiveControlKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "authkey", "password", "token", "controltoken":
		return true
	default:
		return false
	}
}
