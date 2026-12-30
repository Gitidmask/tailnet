package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/config"
	"github.com/Gitidmask/tailnet/core/internal/instance"
	"github.com/Gitidmask/tailnet/core/internal/secure"
	"github.com/Gitidmask/tailnet/core/internal/server"
)

type cliOptions struct {
	DataDir       string
	ConfigPath    string
	ControlListen string
	ControlToken  string
	LogFile       string
}

func parseFlags(args []string, stderr io.Writer) (cliOptions, error) {
	var opts cliOptions
	flags := flag.NewFlagSet("tailnet-core", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.DataDir, "data-dir", "", "data directory override")
	flags.StringVar(&opts.ConfigPath, "config", "", "config.json path override")
	flags.StringVar(&opts.ControlListen, "control-listen", "127.0.0.1:0", "loopback control API listen address")
	flags.StringVar(&opts.ControlToken, "control-token", "", "control API bearer token")
	flags.StringVar(&opts.LogFile, "log-file", "", "log file override")
	if err := flags.Parse(args); err != nil {
		return cliOptions{}, err
	}
	if flags.NArg() != 0 {
		return cliOptions{}, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	return opts, nil
}

func generateToken() (string, error) {
	var raw [32]byte
	if _, err := io.ReadFull(rand.Reader, raw[:]); err != nil {
		return "", fmt.Errorf("generate control token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func resolveControlToken(flagValue, envValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if envValue != "" {
		return envValue, nil
	}
	return generateToken()
}

func writeReady(writer io.Writer, control, proxy string) error {
	payload, err := json.Marshal(struct {
		Control string `json:"control"`
		Proxy   string `json:"proxy"`
	}{
		Control: control,
		Proxy:   proxy,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(writer, "TAILNET_READY %s\n", payload)
	return err
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWithInput(args, os.Stdin, stdout, stderr)
}

func runWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) > 0 && isControlCLICommand(args[0]) {
		return runControlCLI(args[0], args[1:], stdin, stdout, stderr)
	}
	opts, err := parseFlags(args, stderr)
	if err != nil {
		return 2
	}
	if err := runWithOptions(opts, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "tailnet-core: %v\n", err)
		return 1
	}
	return 0
}

func runWithOptions(opts cliOptions, stdout, stderr io.Writer) (retErr error) {
	var secrets []string
	defer func() {
		if retErr != nil {
			retErr = redactError(retErr, secrets)
		}
	}()

	dataDir, err := config.ResolveDataDir(opts.DataDir)
	if err != nil {
		return err
	}
	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = config.ConfigPath(dataDir)
	} else {
		configPath, err = filepath.Abs(configPath)
		if err != nil {
			return fmt.Errorf("resolve config path: %w", err)
		}
	}
	vault, err := secure.OpenVault(dataDir, nil)
	if err != nil {
		return err
	}
	cfg, loadErr := config.Peek(configPath, vault)
	if loadErr != nil {
		if errors.Is(loadErr, secure.ErrVaultKeyMissing) ||
			errors.Is(loadErr, secure.ErrEnvelopeAuth) ||
			errors.Is(loadErr, secure.ErrEnvelopeInvalid) ||
			errors.Is(loadErr, secure.ErrPlaintextRejected) {
			return loadErr
		}
		cfg = config.Default()
	}
	stateDir := config.StateDir(cfg, dataDir)
	lock, err := instance.Acquire(stateDir)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()

	logPath := opts.LogFile
	if logPath == "" {
		logPath = config.LogPath(dataDir)
	} else {
		logPath, err = filepath.Abs(logPath)
		if err != nil {
			return fmt.Errorf("resolve log path: %w", err)
		}
	}
	token, err := resolveControlToken(opts.ControlToken, os.Getenv("TAILNET_CONTROL_TOKEN"))
	if err != nil {
		return err
	}
	secrets = append(secrets, token, cfg.AuthKey, cfg.ProxyAuth.Password)
	if cfg.ProxyAuth.PasswordFile != "" {
		if credentials, authErr := config.ResolveProxyAuth(cfg.ProxyAuth, filepath.Dir(configPath)); authErr == nil && credentials.Enabled {
			secrets = append(secrets, credentials.Password)
		}
	}
	logFile, err := openRotatingLog(logPath, maxLogBytes)
	if err != nil {
		return err
	}
	defer logFile.Close()

	logWriter := newRedactingWriter(io.MultiWriter(stderr, logFile), secrets...)
	logger := log.New(logWriter, "", log.LstdFlags|log.Lmicroseconds)
	applyDefaultMemoryLimit(os.LookupEnv, debug.SetMemoryLimit, logger.Printf)
	app, err := server.New(server.Options{
		DataDir:       dataDir,
		ConfigPath:    configPath,
		ControlListen: opts.ControlListen,
		ControlToken:  token,
		Logger:        logger,
		Vault:         vault,
	})
	if err != nil {
		logger.Printf("tailnet-core: %v", err)
		return err
	}
	if err := app.StartControl(); err != nil {
		logger.Printf("tailnet-core: %v", err)
		return err
	}
	controlAddr := app.ControlAddress()
	sessionPath := controlSessionPath(dataDir)
	if err := writeControlSession(sessionPath, vault, controlAddr, token); err != nil {
		_ = app.Shutdown(context.Background())
		return err
	}
	defer func() {
		if err := removeControlSession(sessionPath); err != nil {
			logger.Printf("tailnet-core: %v", err)
		}
	}()
	appCfg, _, _ := app.Settings()
	proxyAddr := appCfg.ListenAddr
	if err := config.ValidateListenAddr(proxyAddr); err != nil {
		proxyAddr = config.DefaultListenAddr
	}
	if err := writeReady(stdout, controlAddr, proxyAddr); err != nil {
		_ = app.Shutdown(context.Background())
		return fmt.Errorf("write ready line: %w", err)
	}
	logger.Printf("tailnet-core: control API listening on %s", controlAddr)

	runtimeStarted := make(chan struct{})
	go func() {
		defer close(runtimeStarted)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := app.StartRuntime(ctx); err != nil {
			logger.Printf("tailnet-core: %v", err)
		}
	}()

	signals, stop := signal.NotifyContext(context.Background(), shutdownSignals()...)
	defer stop()
	select {
	case <-app.Done():
		logger.Printf("tailnet-core: shutdown complete")
		<-runtimeStarted
		return nil
	case <-signals.Done():
		logger.Printf("tailnet-core: shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := app.Shutdown(ctx)
		cancel()
		<-runtimeStarted
		if err != nil {
			logger.Printf("tailnet-core: shutdown: %v", err)
			return err
		}
		return nil
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
