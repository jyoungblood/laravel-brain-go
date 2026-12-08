// laravel-brain scans source and serves a local development-only architecture viewer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	brain "github.com/jyoungblood/laravel-brain-go"
	"github.com/jyoungblood/laravel-brain-go/catalogue"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"github.com/jyoungblood/laravel-brain-go/transport"
)

type listFlag []string

func (f *listFlag) String() string     { return strings.Join(*f, ",") }
func (f *listFlag) Set(v string) error { *f = append(*f, v); return nil }

const usage = `Laravel Brain — Go architecture viewer (development only)

Usage: laravel-brain COMMAND [options]

  scan             Analyze source and persist a snapshot
  serve            Scan and serve the viewer on 127.0.0.1
  mcp              Serve MCP over standard input/output
  export-context   Export saved architecture context
  generate-rules   Generate agent instructions from a snapshot
  status           Show the saved manifest
  catalogue        Export explicitly configured database metadata

Common options: --project DIR --store FILE --tags TAGS --exclude PATH
Run COMMAND --help for command options.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "laravel-brain:", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string, input io.Reader, output, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		_, err := io.WriteString(output, usage)
		return err
	}
	if args[0] == "--version" || args[0] == "version" {
		_, err := fmt.Fprintln(output, "laravel-brain", transport.Version)
		return err
	}
	command := args[0]
	switch command {
	case "brain:scan":
		command = "scan"
	case "brain:export-context":
		command = "export-context"
	case "brain:generate-rules":
		command = "generate-rules"
	}
	if !strings.Contains("|scan|serve|mcp|export-context|generate-rules|status|catalogue|", "|"+command+"|") {
		return fmt.Errorf("unknown command %q; use --help", command)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", ".", "Go application directory")
	store := flags.String("store", "", "Snapshot file (default PROJECT/.brain/snapshot.json)")
	databaseDriver := flags.String("database-driver", "", "Optional database metadata driver: sqlite, mysql, postgres")
	databaseEnv := flags.String("database-env", "BRAIN_DATABASE_URL", "Environment variable containing database connection string")
	tags := flags.String("tags", "", "Comma-separated Go build tags")
	disableCache := flags.Bool("no-cache-operations", false, "Disable cache operation analysis")
	disableHTTP := flags.Bool("no-http-calls", false, "Disable outgoing HTTP analysis")
	var authPatterns, trustedNames, trustedURIs listFlag
	flags.Var(&authPatterns, "auth-middleware", "Additional qualified auth middleware glob (repeatable)")
	flags.Var(&trustedNames, "trusted-route-name", "Public-write route name exception glob (repeatable)")
	flags.Var(&trustedURIs, "trusted-route-uri", "Public-write route URI exception glob (repeatable)")
	var registrars, dispatchers listFlag
	flags.Var(&registrars, "channel-registrar", "Qualified custom channel registrar symbol (repeatable)")
	flags.Var(&dispatchers, "dispatch-helper", "Qualified custom (context, job) dispatch symbol (repeatable)")
	var sources, views listFlag
	flags.Var(&sources, "source-dir", "Analyze project-relative source directory glob (repeatable)")
	flags.Var(&views, "view-dir", "Search project-relative view directory glob (repeatable)")
	var exclude, reports listFlag
	flags.Var(&exclude, "exclude", "Exclude project-relative directory (repeatable)")
	flags.Var(&reports, "security-report", "Import a project-relative security report (repeatable)")
	var watch, full, dryRun, force bool
	var port int
	var interval time.Duration
	var destination, node, route, format string
	var budget int
	var targets listFlag
	switch command {
	case "scan":
		flags.BoolVar(&watch, "watch", false, "Watch source changes")
		flags.BoolVar(&full, "full", false, "Rebuild even when source is unchanged")
		flags.DurationVar(&interval, "interval", 3*time.Second, "Watch interval (minimum 1s)")
		flags.StringVar(&destination, "output", "", "Also export graph JSON to a file")
	case "serve":
		flags.IntVar(&port, "port", 5175, "Loopback port (0 chooses an available port)")
		flags.BoolVar(&watch, "watch", false, "Watch source changes")
	case "export-context":
		flags.StringVar(&node, "node", "", "Focus node identifier")
		flags.StringVar(&route, "route", "", "Focus route URI, name or label")
		flags.IntVar(&budget, "budget", 6000, "Approximate token budget")
		flags.StringVar(&format, "format", "markdown", "markdown or json")
		flags.StringVar(&destination, "output", "", "Write to a file instead of stdout")
	case "catalogue":
		flags.StringVar(&destination, "output", "", "Write metadata JSON to this file instead of stdout")
	case "generate-rules":
		flags.Var(&targets, "target", "Agent rules target (repeatable, defaults to all)")
		flags.BoolVar(&dryRun, "dry-run", false, "Preview destinations without writing")
		flags.BoolVar(&force, "force", false, "Replace existing instruction files")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if command == "catalogue" {
		if *databaseDriver == "" {
			return errors.New("catalogue requires --database-driver")
		}
		dsn := os.Getenv(*databaseEnv)
		if dsn == "" {
			return fmt.Errorf("database environment variable %s is unset", *databaseEnv)
		}
		data, err := catalogue.Inspect(ctx, *databaseDriver, dsn)
		if err != nil {
			return err
		}
		return writeOutput(destination, data, output)
	}
	root, err := filepath.Abs(*project)
	if err != nil {
		return err
	}
	opts := scanner.Options{ChannelRegistrars: registrars, DispatchHelpers: dispatchers, SourceDirectories: sources, ViewDirectories: views, Exclude: exclude, SecurityReports: reports, DisableCacheOperations: *disableCache, DisableHTTPCalls: *disableHTTP, ExtraAuthMiddleware: authPatterns, TrustedRouteNames: trustedNames, TrustedRouteURIs: trustedURIs}
	if *tags != "" {
		opts.BuildTags = strings.Split(*tags, ",")
	}
	cache := scanner.NewCache()
	engine, err := transport.NewEngine(root, *store, func(ctx context.Context) (*brain.Scan, error) {
		if full {
			cache.Reset()
		}
		scan, err := cache.Scan(ctx, root, opts)
		if err != nil {
			return nil, err
		}
		if *databaseDriver != "" {
			dsn := os.Getenv(*databaseEnv)
			if dsn == "" {
				return nil, fmt.Errorf("database environment variable %s is unset", *databaseEnv)
			}
			data, err := catalogue.Inspect(ctx, *databaseDriver, dsn)
			if err != nil {
				return nil, err
			}
			catalogue.Apply(scan, data)
		}
		return scan, nil
	})
	if err != nil {
		return err
	}
	key, _ := json.Marshal(opts)
	engine.ConfigKey = string(key) + "|" + *databaseDriver + "|" + *databaseEnv
	engine.AlwaysRefresh = *databaseDriver != ""
	engine.SourceFingerprint = func(ctx context.Context) (string, error) { return scanner.InputFingerprint(ctx, root, opts) }
	switch command {
	case "scan":
		_ = engine.Load()
		scan, err := engine.Refresh(ctx, full)
		if err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%v routes, %d nodes, %d edges; %d diagnostics\n", scan.Manifest["totalRoutes"], len(scan.Graph.Nodes), len(scan.Graph.Edges), len(scan.Diagnostics))
		if destination != "" {
			if err = writeOutput(destination, scan.Graph, output); err != nil {
				return err
			}
		}
		if watch {
			engine.Watch(ctx, interval, func(err error) { fmt.Fprintln(stderr, "Rescan failed; prior snapshot retained:", err) })
		}
		return nil
	case "serve":
		if port < 0 || port > 65535 {
			return errors.New("port must be 0–65535")
		}
		if _, err = engine.Refresh(ctx, true); err != nil {
			return err
		}
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return err
		}
		defer listener.Close()
		server := &http.Server{Handler: transport.NewHandler(engine, transport.HTTPOptions{Authority: listener.Addr().String(), Context: ctx}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
		if _, err = fmt.Fprintf(output, "Open http://%s/_laravel-brain/\n", listener.Addr()); err != nil {
			return err
		}
		if watch {
			go engine.Watch(ctx, 3*time.Second, func(err error) { fmt.Fprintln(stderr, "Rescan failed; prior snapshot retained:", err) })
		}
		done := make(chan struct{})
		defer close(done)
		shutdownComplete := make(chan error, 1)
		go func() {
			select {
			case <-ctx.Done():
				shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				err := server.Shutdown(shutdown)
				if err != nil {
					// Shutdown leaves active connections open when its deadline expires.
					_ = server.Close()
				}
				shutdownComplete <- err
			case <-done:
			}
		}()
		err = server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			// Serve returns as soon as Shutdown closes the listener. Wait for
			// active handlers before main can exit and terminate the process.
			return <-shutdownComplete
		}
		return err
	case "mcp":
		_ = engine.Load()
		return engine.ServeStdio(ctx, input, output)
	default:
		if err = engine.Load(); err != nil {
			return err
		}
		scan, err := engine.Current()
		if err != nil {
			return err
		}
		switch command {
		case "status":
			return writeOutput("", scan.Manifest, output)
		case "export-context":
			if budget < 1 {
				return errors.New("budget must be positive")
			}
			if format != "markdown" && format != "json" {
				return errors.New("format must be markdown or json")
			}
			value, err := brain.Context(scan, node, route, budget)
			if err != nil {
				return err
			}
			if format == "json" {
				return writeOutput(destination, value, output)
			}
			text, _ := value["markdown"].(string)
			if destination != "" {
				return transport.AtomicWrite(destination, []byte(text))
			}
			_, err = io.WriteString(output, text)
			return err
		case "generate-rules":
			status, value, err := transport.GenerateRules(scan, engine.Project, targets, force, dryRun)
			if err != nil {
				return err
			}
			if err = writeOutput("", value, output); err != nil {
				return err
			}
			if status == 409 {
				return errors.New("instruction files exist; review them or use --force")
			}
			return nil
		}
	}
	return nil
}
func writeOutput(path string, value any, w io.Writer) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if path != "" {
		return transport.AtomicWrite(path, data)
	}
	_, err = w.Write(data)
	return err
}
