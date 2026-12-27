package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/config"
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

func runControlCLI(command string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseControlCLIOptions(command, args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "tailnet-core %s: %v\n", command, err)
		return 2
	}
	if err := executeControlCLI(command, opts, stdout); err != nil {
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

func executeControlCLI(command string, opts controlCLIOptions, stdout io.Writer) (retErr error) {
	dataDir, err := config.ResolveDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	session, err := readControlSession(controlSessionPath(dataDir))
	if err != nil {
		return err
	}
	defer func() {
		if retErr != nil {
			retErr = redactError(retErr, []string{session.Token})
		}
	}()
	return executeControlRequest(command, session, stdout)
}

func executeControlRequest(command string, session controlSession, stdout io.Writer) error {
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
