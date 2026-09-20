package main

import (
	"context"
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
	"github.com/odango-chan/ca-5gc-sim/internal/fact"
	"github.com/odango-chan/ca-5gc-sim/internal/httpapi"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ca-5gc-sim <serve|check-config> --config FILE")
	}
	switch args[0] {
	case "check-config":
		return checkConfig(args[1:])
	case "serve":
		return serve(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
func catalog() *binding.Catalog {
	c := binding.NewCatalog()
	binding.RegisterOwnerSkeletons(c)
	return c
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
func checkConfig(args []string) error {
	path, err := parseConfigFlag("check-config", args)
	if err != nil {
		return err
	}
	_, _, err = config.Load(path, catalog(), "schemas/v1alpha1/schema.lock.json")
	return err
}
func serve(args []string) error {
	path, err := parseConfigFlag("serve", args)
	if err != nil {
		return err
	}
	cat := catalog()
	cfg, digest, err := config.Load(path, cat, "schemas/v1alpha1/schema.lock.json")
	if err != nil {
		return err
	}
	lock, err := fact.LoadSchemaLock("schemas/v1alpha1/schema.lock.json")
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
	a, err := app.New(cfg, digest, sched, fabric, lock)
	if err != nil {
		return err
	}
	_ = a.Establish(context.Background())
	ln, err := net.Listen("tcp", cfg.Spec.Process.Listen)
	if err != nil {
		return fmt.Errorf("LISTEN_IN_USE: %w", err)
	}
	server := &http.Server{Handler: httpapi.New(a).Handler()}
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-sigCtx.Done()
		a.Drain(context.Background())
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	err = server.Serve(ln)
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
