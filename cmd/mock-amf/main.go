// Command mock-amf is an independent HTTP/2 SBI test peer for real OpenAMSM
// SMF/MAS and Agent Host flows. It is not a production AMF and does not host
// the env-5gc-sim WorldStore or C2/C6 APIs.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `mock-amf - Mock AMF HTTP/2 SBI test peer

Usage:
  mock-amf serve --config <file> [--scenario <file>] [--listen addr]
  mock-amf run   --config <file> [--scenario <file>] [--listen addr]

Flags:
  --config       Mock AMF YAML configuration (required)
  --scenario     Standalone scenario YAML overriding config.scenario
  --listen       Override listen address (host:port; port 0 is allowed)
  --json         Emit the scenario result as one JSON object on stdout
  --log-level    error|warn|info|debug (default info)

The peer serves standard Nsmf/Namf paths plus separate /mock-amf/v1 test-control
endpoints. It never falls back to HTTP/1.1.`)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	mode := args[0]
	if mode == "-h" || mode == "--help" || mode == "help" {
		usage(stdout)
		return 0
	}
	if mode != "serve" && mode != "run" {
		fmt.Fprintf(stderr, "unknown command %q\n", mode)
		usage(stderr)
		return 2
	}
	fs := flag.NewFlagSet(mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "configuration YAML")
	scenarioPath := fs.String("scenario", "", "standalone scenario YAML")
	listen := fs.String("listen", "", "override listen address")
	jsonOut := fs.Bool("json", false, "emit JSON result")
	logLevel := fs.String("log-level", "info", "log level")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *configPath == "" {
		fmt.Fprintln(stderr, "--config is required")
		return 2
	}
	cfg, err := mockamf.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}
	if *scenarioPath != "" {
		sc, err := mockamf.LoadScenario(*scenarioPath)
		if err != nil {
			fmt.Fprintf(stderr, "scenario: %v\n", err)
			return 1
		}
		cfg.Scenario = &sc
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	logger := log.New(stderr, "mock-amf ", log.LstdFlags|log.LUTC)
	switch *logLevel {
	case "error":
		logger.SetOutput(io.Discard)
	case "warn", "info", "debug":
	default:
		fmt.Fprintf(stderr, "invalid --log-level %q\n", *logLevel)
		return 2
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		fmt.Fprintf(stderr, "listen %q: %v\n", cfg.Listen, err)
		return 1
	}
	actual := ln.Addr().String()
	// If the configured callback root uses port 0, bind it to the real port so
	// the real SMF can reach the status callback.
	if u, err := url.Parse(cfg.AMFApiRoot); err == nil && u.Port() == "0" {
		host := u.Hostname()
		u.Host = net.JoinHostPort(host, portOf(actual))
		cfg.AMFApiRoot = u.String()
	}
	peer := mockamf.NewPeer(cfg, logger)
	srv := mockamf.NewH2CServer(peer.Handler())
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	fmt.Fprintf(stdout, "MOCK_AMF_READY listen=http://%s amfApiRoot=%s nsmfApiRoot=%s routing=%s\n",
		actual, cfg.AMFApiRoot, cfg.NsmfApiRoot, cfg.Routing)
	if f, ok := stdout.(*os.File); ok {
		_ = f.Sync()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	exit := 0
	if cfg.Scenario != nil {
		runCtx, cancel := context.WithTimeout(ctx, cfg.ScenarioTimeout.Value())
		res, err := peer.RunScenario(runCtx, *cfg.Scenario)
		cancel()
		if res != nil {
			if *jsonOut {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				_ = enc.Encode(res)
			} else {
				fmt.Fprintf(stdout, "SCENARIO %s status=%s\n", res.Scenario, res.Status)
				for _, st := range res.Steps {
					fmt.Fprintf(stdout, "STEP %d %-24s ue=%d %s", st.Index, st.Action, st.UE, st.Status)
					if st.Detail != "" {
						fmt.Fprintf(stdout, " detail=%q", st.Detail)
					}
					fmt.Fprintln(stdout)
				}
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "scenario failed: %v\n", err)
			exit = 1
		}
		if mode == "run" {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = srv.Shutdown(shutdownCtx)
			shutdownCancel()
			return exit
		}
	}

	if mode == "run" {
		fmt.Fprintln(stderr, "run mode requires a configured scenario")
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(shutdownCtx)
		shutdownCancel()
		return 2
	}

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && err.Error() != "http: Server closed" {
			fmt.Fprintf(stderr, "server: %v\n", err)
			return 1
		}
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	return exit
}

func portOf(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "0"
	}
	return port
}
