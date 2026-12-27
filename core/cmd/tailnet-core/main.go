package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/Gitidmask/tailnet/core/internal/config"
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
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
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

func runWithOptions(opts cliOptions, stdout, stderr io.Writer) error {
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
	logPath := opts.LogFile
	if logPath == "" {
		logPath = config.LogPath(dataDir)
	} else {
		logPath, err = filepath.Abs(logPath)
		if err != nil {
			return fmt.Errorf("resolve log path: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return fmt.Errorf("create log directory: %w", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", logPath, err)
	}
	defer logFile.Close()

	logger := log.New(io.MultiWriter(stderr, logFile), "", log.LstdFlags|log.Lmicroseconds)
	token, err := resolveControlToken(opts.ControlToken, os.Getenv("TAILNET_CONTROL_TOKEN"))
	if err != nil {
		logger.Printf("tailnet-core: %v", err)
		return err
	}
	app, err := server.New(server.Options{
		DataDir:       dataDir,
		ConfigPath:    configPath,
		ControlListen: opts.ControlListen,
		ControlToken:  token,
		Logger:        logger,
	})
	if err != nil {
		logger.Printf("tailnet-core: %v", err)
		return err
	}
	if err := app.StartControl(); err != nil {
		logger.Printf("tailnet-core: %v", err)
		return err
	}
	cfg, _, _ := app.Settings()
	controlAddr := app.ControlAddress()
	proxyAddr := cfg.ListenAddr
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
