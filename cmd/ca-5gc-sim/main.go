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
		return fmt.Errorf("usage: ca-5gc-sim <serve|serve-standalone|check-config|contract-info>")
	}
	switch args[0] {
	case "check-config":
		return checkConfig(args[1:])
	case "serve":
		return serve(args[1:])
	case "serve-standalone":
		return serveStandalone(args[1:])
	case "contract-info":
		return contractInfo(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func newStandaloneApp(cfg config.Config, digest string, schemaLock []byte, loggers ...observability.Logger) (*app.App, error) {
	lock, err := config.ParseSchemaLock(schemaLock)
	if err != nil {
		return nil, err
	}
	sched := binding.NewStandaloneLocalScheduler(cfg.Spec.World.SchedulerBindingRef)
	fabric, err := binding.NewStandalonePFCPUdp(cfg.Spec.N4.SMF.Local, cfg.Spec.N4.SMF.Peer, cfg.Spec.N4.UPF.Local, cfg.Spec.N4.ResponseTimeout, loggers...)
	if err != nil {
		return nil, err
	}
	return app.New(cfg, digest, sched, fabric, lock, loggers...)
}

func serveStandalone(args []string) error {
	path, level, err := parseServeFlags("serve-standalone", args)
	if err != nil {
		return err
	}
	cfg, digest, err := config.LoadStandalone(path, schema.SchemaLock)
	if err != nil {
		return err
	}
	logger := consoleLogger(level)
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Spec.Process.Listen)
	if err != nil {
		return fmt.Errorf("LISTEN_IN_USE: %w", err)
	}
	if err := a.Establish(context.Background()); err != nil {
		_ = ln.Close()
		return fmt.Errorf("standalone local binding startup failed: %w", err)
	}
	if !a.Ready() {
		_ = ln.Close()
		return fmt.Errorf("standalone local bindings did not reach READY")
	}
	ready := readyEvent(a, "standalone", ln.Addr().String())
	ready.Fields = append(ready.Fields,
		observability.Field{Key: "smfN4Local", Value: cfg.Spec.N4.SMF.Local},
		observability.Field{Key: "smfPeer", Value: cfg.Spec.N4.SMF.Peer},
		observability.Field{Key: "upfN4Local", Value: cfg.Spec.N4.UPF.Local},
		observability.Field{Key: "n4", Value: "SOCKETS_BOUND"},
		observability.Field{Key: "fabric", Value: "UNAVAILABLE"})
	logger.Emit(ready)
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

func catalog() *binding.Catalog {
	c := binding.NewCatalog()
	binding.RegisterOwnerAdapters(c)
	return c
}
func contractInfo(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("contract-info takes no arguments")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"apiProfile":        "connectionagent.io/v1alpha1",
		"processConfigKind": "FiveGCSimProcessConfig",
		"contractVersion":   "v1",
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
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var identity struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &identity); err == nil && identity.Kind == "FiveGCSimStandaloneConfig" {
		_, _, err = config.LoadStandalone(path, schema.SchemaLock)
		return err
	}
	_, _, err = config.Load(path, catalog(), schema.SchemaLock)
	return err
}
func serve(args []string) error {
	path, level, err := parseServeFlags("serve", args)
	if err != nil {
		return err
	}
	cat := catalog()
	cfg, digest, err := config.Load(path, cat, schema.SchemaLock)
	if err != nil {
		return err
	}
	lock, err := config.ParseSchemaLock(schema.SchemaLock)
	if err != nil {
		return err
	}
	sched, err := cat.Scheduler(cfg.Spec.Bindings.Scheduler.Adapter, cfg.Spec.Bindings.Scheduler.BindingRef, cfg.Spec.Bindings.Scheduler.ConnectionRef)
	if err != nil {
		return err
	}
	fabric, err := cat.Fabric(cfg.Spec.Bindings.Fabric.Adapter, cfg.Spec.Bindings.Fabric.ConnectionRef)
	if err != nil {
		return err
	}
	logger := consoleLogger(level)
	a, err := app.New(cfg, digest, sched, fabric, lock, logger)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Spec.Process.Listen)
	if err != nil {
		return fmt.Errorf("LISTEN_IN_USE: %w", err)
	}
	server := &http.Server{Handler: httpapi.New(a).Handler()}
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		serveErr <- err
	}()

	callbackEndpoint, err := callbackEndpointForListener(cfg.Spec.Process.Listen, ln.Addr().String())
	if err != nil {
		_ = server.Close()
		<-serveErr
		return err
	}
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go retryEstablishLogged(sigCtx, a.EstablishWithCallback, callbackEndpoint, logger, readyEvent(a, "integrated", ln.Addr().String()))
	select {
	case err := <-serveErr:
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

func callbackEndpointForListener(configured, actual string) (string, error) {
	host, _, err := net.SplitHostPort(configured)
	if err != nil {
		return "", fmt.Errorf("invalid configured listen address: %w", err)
	}
	_, port, err := net.SplitHostPort(actual)
	if err != nil {
		return "", fmt.Errorf("invalid actual listen address: %w", err)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/internal/fabric/delivery", nil
}
