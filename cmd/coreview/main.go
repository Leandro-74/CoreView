// Command coreview is the CoreView server (API only, no GUI yet).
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
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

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
		return errors.New("usage: coreview <serve|version>")
	}
	switch args[0] {
	case "version":
		fmt.Println("coreview", version)
		return nil
	case "serve":
		return serve(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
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
	srv, err := server.New(server.Config{Store: st, AdminToken: adminToken, Logger: logger})
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 * 1024,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	mode := "plaintext (loopback/opt-in)"
	if tlsConfigured {
		mode = "tls"
	}
	logger.Info("coreview serving", "listen", *listen, "mode", mode, "version", version)
	var serveErr error
	if tlsConfigured {
		serveErr = httpServer.ListenAndServeTLS(*tlsCert, *tlsKey)
	} else {
		serveErr = httpServer.ListenAndServe()
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}
