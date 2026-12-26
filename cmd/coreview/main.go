// Command coreview is the CoreView server (HTTP API and embedded web dashboard).
//
// Security defaults:
//   - COREVIEW_ADMIN_TOKEN (env, min 16 chars) is required; it is
//     never stored on disk or printed.
//   - Plaintext HTTP is refused on non-loopback addresses unless
//     COREVIEW_ALLOW_PLAINTEXT_HTTP=1 is set explicitly (e.g. behind
//     a TLS-terminating reverse proxy or an encrypted tunnel).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"coreview/internal/notify"
	"coreview/internal/report"
	"coreview/internal/server"
	"coreview/internal/store"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "coreview:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: coreview <serve|version|backup|restore>")
	}
	switch args[0] {
	case "version":
		fmt.Println("coreview", version)
		return nil
	case "serve":
		return serve(args[1:])
	case "backup":
		return backupCmd(args[1:])
	case "restore":
		return restoreCmd(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// backupCmd writes a consistent VACUUM INTO copy of the database.
// The server may keep running: the store serializes the copy.
func backupCmd(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "directory holding coreview.db")
	out := fs.String("out", "", "backup destination file (must not exist)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("-out is required")
	}
	dbPath := filepath.Join(*dataDir, "coreview.db")
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("database not found at %s: run serve first or fix -data-dir", dbPath)
		}
		return err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Backup(*out); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "backup written to %s\n", *out)
	return nil
}

// restoreCmd replaces coreview.db with a validated backup copy.
// The server must be stopped; the command does not check this.
func restoreCmd(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "directory holding coreview.db")
	in := fs.String("in", "", "backup file to restore from")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *in == "" {
		return errors.New("-in is required")
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return err
	}
	dest := filepath.Join(*dataDir, "coreview.db")
	if err := store.RestoreFile(*in, dest); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "restored %s -> %s\n", *in, dest)
	return nil
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8080", "listen address (host:port)")
	dataDir := fs.String("data-dir", "data", "directory for the SQLite database and local state")
	tlsCert := fs.String("tls-cert-file", "", "TLS certificate file (requires -tls-key-file)")
	tlsKey := fs.String("tls-key-file", "", "TLS private key file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	adminToken := os.Getenv("COREVIEW_ADMIN_TOKEN")
	if adminToken == "" {
		return errors.New("COREVIEW_ADMIN_TOKEN is not set (minimum 16 characters)")
	}
	tlsConfigured := *tlsCert != "" && *tlsKey != ""
	if (*tlsCert == "") != (*tlsKey == "") {
		return errors.New("-tls-cert-file and -tls-key-file must be given together")
	}
	allowPlaintext := os.Getenv("COREVIEW_ALLOW_PLAINTEXT_HTTP") == "1"
	if !tlsConfigured && !server.PlaintextAllowed(*listen, allowPlaintext) {
		return fmt.Errorf("refusing plaintext HTTP on non-loopback %q: configure TLS certificates, bind loopback behind a reverse proxy, or set COREVIEW_ALLOW_PLAINTEXT_HTTP=1 explicitly", *listen)
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(*dataDir, "coreview.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	bootTime := time.Now().UTC()
	registry, err := notify.LoadRegistry(os.Getenv)
	if err != nil {
		return fmt.Errorf("notify configuration: %w", err)
	}
	channels := registry.List()
	deadmanURL, deadmanMinutes, err := report.LoadDeadmanConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("dead-man configuration: %w", err)
	}
	scheduler := &report.Scheduler{
		Store: st, BootTime: bootTime, Logger: logger,
		DeadmanURL: deadmanURL, DeadmanInterval: time.Duration(deadmanMinutes) * time.Minute,
	}
	srv, err := server.New(server.Config{
		Store: st, AdminToken: adminToken, Logger: logger, BootTime: bootTime,
		NotifyChannels:      channels,
		CookieSecure:        os.Getenv("COREVIEW_COOKIE_SECURE") == "1",
		TrustForwardedProto: os.Getenv("COREVIEW_TRUST_FORWARDED_PROTO") == "1",
	})
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 * 1024,
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	startBG := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	startBG(func() { runRetentionLoop(ctx, st, logger) })
	startBG(func() { runFleetOutageLoop(ctx, st, logger, bootTime) })
	startBG(func() { runAlertLoop(ctx, srv, logger) })
	if len(channels) > 0 {
		dispatcher := &notify.Dispatcher{Store: st, Channels: channels, Logger: logger}
		startBG(func() { dispatcher.Run(ctx, 15*time.Second) })
	}
	startBG(func() { scheduler.Run(ctx) })

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	mode := "plaintext (loopback/opt-in)"
	if tlsConfigured {
		mode = "tls"
	}
	logger.Info("coreview serving", "listen", ln.Addr().String(), "mode", mode, "version", version, "notify_channels", registry.Types(), "deadman_configured", deadmanURL != "")
	var serveErr error
	if tlsConfigured {
		serveErr = httpServer.ServeTLS(ln, *tlsCert, *tlsKey)
	} else {
		serveErr = httpServer.Serve(ln)
	}
	stop()
	<-shutdownDone
	wg.Wait()
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

// runRetentionLoop runs tiered retention at startup and hourly
// until shutdown (#7). Failures are logged, never fatal: a missed
// pass is retried on the next tick.
func runRetentionLoop(ctx context.Context, st *store.Store, logger *slog.Logger) {
	run := func() {
		stats, err := st.RunRetention(time.Now())
		if err != nil {
			logger.Error("retention run failed", "error", err)
			return
		}
		logger.Info("retention run complete",
			"raw_deleted", stats.RawDeleted,
			"rollup_5m_deleted", stats.Rollup5mDeleted,
			"rollup_1h_deleted", stats.Rollup1hDeleted)
	}
	run()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

// runFleetOutageLoop evaluates fleet correlation each minute and
// stores server_correlated_outage markers once per window (#8).
// Failures are logged, never fatal.
func runFleetOutageLoop(ctx context.Context, st *store.Store, logger *slog.Logger, bootTime time.Time) {
	run := func() {
		expected, err := st.GetInterval()
		if err != nil {
			logger.Error("fleet outage evaluation failed", "error", err)
			return
		}
		created, start, err := st.DetectFleetOutage(time.Now().UTC(), bootTime, expected)
		if err != nil {
			logger.Error("fleet outage evaluation failed", "error", err)
			return
		}
		if created > 0 {
			logger.Info("fleet outage recorded", "devices", created, "window_start", start)
		}
	}
	run()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

// runAlertLoop evaluates alert rules every 30 seconds (#10).
// Failures are logged, never fatal: the next tick retries.
func runAlertLoop(ctx context.Context, srv *server.Server, logger *slog.Logger) {
	run := func() {
		if err := srv.EvaluateAlerts(time.Now().UTC()); err != nil {
			logger.Error("alert evaluation failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
