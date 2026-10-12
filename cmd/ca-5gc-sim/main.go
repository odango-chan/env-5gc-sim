package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/odango-chan/ca-5gc-sim/internal/app"
	"github.com/odango-chan/ca-5gc-sim/internal/binding"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/httpapi"
	"github.com/odango-chan/ca-5gc-sim/internal/observability"
	schema "github.com/odango-chan/ca-5gc-sim/schemas/v1alpha1"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ca-5gc-sim <serve|check-config|contract-info>")
	}
	switch args[0] {
	case "check-config":
		return checkConfig(args[1:])
	case "serve":
		return serve(args[1:])
	case "contract-info":
		return contractInfo(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func contractInfo(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("contract-info takes no arguments")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"apiProfile":        "connectionagent.io/v1alpha1",
		"processConfigKind": "FiveGCSimProcessConfig",
		"contractVersion":   config.ProcessConfigContractVersion,
		"schemaLockDigest":  config.SchemaLockDigest(schema.SchemaLock),
	})
}

func parseConfigFlag(name string, args []string) (string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	path := fs.String("config", "", "process config file")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if *path == "" {
		return "", fmt.Errorf("--config is required")
	}
	return *path, nil
}

func parseServeFlags(name string, args []string) (string, string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	path := fs.String("config", "", "process config file")
	level := fs.String("log-level", "info", "console log level: info or debug")
	if err := fs.Parse(args); err != nil {
		return "", "", err
	}
	if *path == "" {
		return "", "", fmt.Errorf("--config is required")
	}
	if *level != "info" && *level != "debug" {
		return "", "", fmt.Errorf("--log-level must be info or debug")
	}
	return *path, *level, nil
}

func consoleLogger(level string) *observability.Console {
	verbosity := observability.Info
	if level == "debug" {
		verbosity = observability.Debug
	}
	return observability.NewConsole(os.Stdout, verbosity)
}

func newProcessApp(cfg config.Config, digest string, schemaLock []byte, loggers ...observability.Logger) (*app.App, error) {
	lock, err := config.ParseSchemaLock(schemaLock)
	if err != nil {
		return nil, err
	}
	sched := binding.NewProcessScheduler(cfg.Spec.World.SchedulerBindingRef)
	transport, err := binding.NewPFCPUdp(cfg.Spec.N4.SMF.Local, cfg.Spec.N4.SMF.Peer, cfg.Spec.N4.UPF.Local, cfg.Spec.N4.ResponseTimeout, loggers...)
	if err != nil {
		return nil, err
	}
	return app.New(cfg, digest, sched, transport, lock, loggers...)
}

func checkConfig(args []string) error {
	path, err := parseConfigFlag("check-config", args)
	if err != nil {
		return err
	}
	_, _, err = config.LoadProcess(path, schema.SchemaLock)
	return err
}

func serve(args []string) error {
	path, level, err := parseServeFlags("serve", args)
	if err != nil {
		return err
	}
	cfg, digest, err := config.LoadProcess(path, schema.SchemaLock)
	if err != nil {
		return err
	}
	logger := consoleLogger(level)
	a, err := newProcessApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Spec.Process.Listen)
	if err != nil {
		return fmt.Errorf("LISTEN_IN_USE: %w", err)
	}
	if err := a.Establish(context.Background()); err != nil {
		_ = ln.Close()
		a.Drain(context.Background())
		return fmt.Errorf("local process startup failed: %w", err)
	}
	a.MarkOwnerHTTPReady()
	if !a.Ready() {
		_ = ln.Close()
		a.Drain(context.Background())
		return fmt.Errorf("local process resources did not reach READY")
	}
	w := a.World().Spec
	logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "READY", Fields: observability.Fields(
		"owner", ln.Addr().String(), "smfN4", cfg.Spec.N4.SMF.Local, "smfPeer", cfg.Spec.N4.SMF.Peer,
		"upfN4", cfg.Spec.N4.UPF.Local, "world", w.WorldRef, "generation", w.WorldGeneration,
	)})
	server := &http.Server{Handler: httpapi.New(a).Handler()}
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		serveErr <- err
	}()
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serveErr:
		a.Drain(context.Background())
		return err
	case <-sigCtx.Done():
		logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Notice, Name: "STOPPING", Fields: observability.Fields("reason", "SIGNAL")})
		a.Drain(context.Background())
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
		return <-serveErr
	}
}
