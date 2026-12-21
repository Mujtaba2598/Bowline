// Command bowline-apiserver runs the Bowline control plane: API server,
// scheduler, controllers, intelligence engine and automation engine in a
// single process.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Mujtaba2598/Bowline/internal/server"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	var (
		dataDir       = flag.String("data-dir", envOr("BOWLINE_DATA_DIR", "./.bowline"), "directory for the database, keys and runtime state")
		listen        = flag.String("listen", envOr("BOWLINE_LISTEN", ":8080"), "address to listen on")
		tlsCert       = flag.String("tls-cert", envOr("BOWLINE_TLS_CERT", ""), "TLS certificate file (enables HTTPS)")
		tlsKey        = flag.String("tls-key", envOr("BOWLINE_TLS_KEY", ""), "TLS private key file")
		clientCA      = flag.String("client-ca", envOr("BOWLINE_CLIENT_CA", ""), "CA bundle for agent client certificates; requires agents to present a verified certificate")
		adminPassword = flag.String("admin-password", "", "initial admin password (default: BOWLINE_ADMIN_PASSWORD or generated and written to <data-dir>/admin-password)")
		joinToken     = flag.String("token", "", "agent join token (default: BOWLINE_JOIN_TOKEN or generated in <data-dir>/join-token)")
		webDir        = flag.String("web-dir", envOr("BOWLINE_WEB_DIR", ""), "directory with the built dashboard (optional)")
		tokenTTL      = flag.Duration("token-ttl", 12*time.Hour, "user session token lifetime")
		nodeTimeout   = flag.Duration("node-timeout", 15*time.Second, "time after which a silent node is marked NotReady")
		rateLimit     = flag.Float64("rate-limit", 200, "sustained HTTP requests per second per client")
		rateBurst     = flag.Int("rate-burst", 400, "HTTP request burst per client")
		disableCtl    = flag.Bool("disable-controllers", false, "disable the controller manager")
		disableIntel  = flag.Bool("disable-intelligence", false, "disable the intelligence engine")
		disableAuto   = flag.Bool("disable-automation", false, "disable the automation engine")
		logLevel      = flag.String("log-level", envOr("BOWLINE_LOG_LEVEL", "info"), "log level: debug, info, warn, error")
		logFormat     = flag.String("log-format", "text", "log format: text or json")
		showVersion   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Get())
		return
	}

	var lvl slog.Level
	switch *logLevel {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	var handler slog.Handler
	if *logFormat == "json" {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	} else {
		handler = slog.NewTextHandler(os.Stderr, opts)
	}
	logger := slog.New(handler).With("component", "apiserver")
	slog.SetDefault(logger)

	cfg := server.Config{
		DataDir: *dataDir, ListenAddr: *listen, TLSCertFile: *tlsCert, TLSKeyFile: *tlsKey, ClientCAFile: *clientCA,
		AdminPassword: *adminPassword, JoinToken: *joinToken, WebDir: *webDir, TokenTTL: *tokenTTL,
		NodeTimeout: *nodeTimeout, RateLimitPerSecond: *rateLimit, RateLimitBurst: *rateBurst,
		EnableControllers: !*disableCtl, EnableIntelligence: !*disableIntel, EnableAutomation: !*disableAuto,
	}
	srv, err := server.New(cfg, logger)
	if err != nil {
		logger.Error("failed to initialize server", "error", err)
		os.Exit(1)
	}
	if err := srv.Start(context.Background()); err != nil {
		logger.Error("failed to start server", "error", err)
		os.Exit(1)
	}
	logger.Info("bowline control plane is ready", "version", version.Version, "listen", *listen, "dataDir", *dataDir,
		"dashboard", *webDir != "", "tls", *tlsCert != "")

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	exitCode := 0
	select {
	case s := <-sig:
		logger.Info("shutdown signal received", "signal", s.String())
	case err := <-srv.ServeError():
		if err != nil {
			logger.Error("HTTP server failed", "error", err)
			exitCode = 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("shutdown completed with errors", "error", err)
		exitCode = 1
	} else {
		logger.Info("shutdown complete")
	}
	os.Exit(exitCode)
}
