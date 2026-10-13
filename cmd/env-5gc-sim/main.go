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

	"github.com/odango-chan/env-5gc-sim/internal/app"
	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	schema "github.com/odango-chan/env-5gc-sim/internal/contractschema"
	"github.com/odango-chan/env-5gc-sim/internal/httpapi"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: env-5gc-sim <serve|check-config|contract-info>")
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

func readyEvent(a *app.App, mode, listen string) observability.Event {
	w := a.World().Spec
	return observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "READY", Fields: observability.Fields("mode", mode, "listen", listen, "world", w.WorldRef, "generation", w.WorldGeneration)}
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
	lock, err := config.ParseSchemaLock(schema.SchemaLock)
	if err != nil {
		return err
	}
	sched := binding.NewProcessScheduler(config.ProcessSchedulerBindingRef(cfg.Spec.World.WorldGeneration))
	fabric, err := binding.NewPFCPUdp(cfg.Spec.N4.SMF.Local, cfg.Spec.N4.SMF.Peer, cfg.Spec.N4.UPF.Local, cfg.Spec.N4.ResponseTimeout)
	if err != nil {
		return err
	}
	logger := consoleLogger(level)
	a, err := app.New(cfg, digest, sched, fabric, lock, logger)
	if err != nil {
		return err
	}
	providerLn, err := net.Listen("tcp", cfg.Spec.Process.ProviderListen)
	if err != nil {
		return fmt.Errorf("PROVIDER_LISTEN_IN_USE: %w", err)
	}
	controlLn, err := net.Listen("tcp", cfg.Spec.Process.ControlListen)
	if err != nil {
		_ = providerLn.Close()
		return fmt.Errorf("CONTROL_LISTEN_IN_USE: %w", err)
	}
	api := httpapi.New(a)
	providerServer := &http.Server{Handler: api.ProviderHandler()}
	controlServer := &http.Server{Handler: api.ControlHandler()}
	serveErr := make(chan error, 2)
	serve := func(server *http.Server, ln net.Listener) {
		err := server.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		serveErr <- err
	}
	go serve(providerServer, providerLn)
	go serve(controlServer, controlLn)

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go retryEstablishLogged(sigCtx, func(ctx context.Context, _ string) error { return a.Establish(ctx) }, "", logger, readyEvent(a, "process-local-n4", providerLn.Addr().String()+","+controlLn.Addr().String()))
	select {
	case err := <-serveErr:
		_ = providerServer.Close()
		_ = controlServer.Close()
		return err
	case <-sigCtx.Done():
		logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Notice, Name: "STOPPING", Fields: observability.Fields("reason", "SIGNAL")})
		a.Drain(context.Background())
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = providerServer.Shutdown(ctx)
		_ = controlServer.Shutdown(ctx)
		first := <-serveErr
		second := <-serveErr
		if first != nil {
			return first
		}
		return second
	}
}

// retryEstablish keeps a served process in BINDING until its external owner
// bindings become available. Lab materialization starts the owners in
// dependency order, but their readiness is asynchronous; a single failed bind
// would otherwise leave the process permanently not-ready.
func retryEstablish(ctx context.Context, establish func(context.Context, string) error, callbackEndpoint string) {
	retryEstablishLogged(ctx, establish, callbackEndpoint, nil, observability.Event{})
}

func retryEstablishLogged(ctx context.Context, establish func(context.Context, string) error, callbackEndpoint string, logger observability.Logger, ready observability.Event) {
	const retryInterval = 100 * time.Millisecond
	ticker := time.NewTicker(retryInterval)
	defer ticker.Stop()
	attempts := 0
	for {
		if err := establish(ctx, callbackEndpoint); err == nil {
			if logger != nil {
				logger.Emit(ready)
			}
			return
		} else {
			if attempts == 0 && logger != nil {
				logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Notice, Name: "BINDING_UNAVAILABLE", Fields: observability.Fields("reason", "OWNER_BINDING_UNAVAILABLE")})
			}
		}
		attempts++
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
