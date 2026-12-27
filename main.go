package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/httpserver"
	"SlowMeet/internal/turnserver"
	"SlowMeet/internal/udpbuf"
	"SlowMeet/internal/webrtc"
)

// buildRevision is the commit the app was built from: SLOWMEET_REVISION, which
// the image sets, else what Go recorded for a build in a checkout.
func buildRevision() string {
	if revision := os.Getenv("SLOWMEET_REVISION"); revision != "" {
		return revision
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return "unknown"
}

func main() {
	if err := run(); err != nil {
		slog.Error("server_failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	logger := httpserver.NewLogger(cfg.LogLevel)
	// The built-in TURN relay binds its ports before anything else starts, so
	// an enabled relay that cannot serve stops the process here instead of
	// leaving calls to fail later. It is inert when TURN_SERVER_ENABLED is off.
	relay, err := turnserver.Start(cfg, logger)
	if err != nil {
		return fmt.Errorf("start TURN relay: %w", err)
	}
	app := httpserver.New(cfg, logger)
	if cfg.TURNServerEnabled {
		// The two packages do not know each other; their stats types have the
		// same fields, and the conversion stops compiling if they drift apart.
		app.SetTURNStats(func() httpserver.TURNStats { return httpserver.TURNStats(relay.Stats()) })
	}
	// Package-level code that logs through slog.Default() (for example the
	// offer-send debug record in internal/signaling) must honor LOG_LEVEL too.
	slog.SetDefault(logger)
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		// The hub resets the read deadline on every upgraded WebSocket after
		// the handshake (internal/signaling/hub.go), so this only bounds
		// ordinary request reads.
		ReadTimeout: 15 * time.Second,
		IdleTimeout: 2 * time.Minute,
	}
	logger.Info("server_starting", "addr", cfg.HTTPAddr)
	// Container-aware runtime defaults (Go >= 1.25 derives GOMAXPROCS from the
	// cgroup CPU limit) silently change scheduling behavior between deploy
	// environments; record the effective values at startup.
	logger.Info("runtime_info",
		"go", runtime.Version(),
		"max_procs", runtime.GOMAXPROCS(0),
		"num_cpu", runtime.NumCPU(),
		"mem_limit_bytes", debug.SetMemoryLimit(-1),
		"aes_hw", webrtc.HardwareAES(),
		"revision", buildRevision(),
		"trusted_proxies", len(cfg.TrustedProxyCIDRs))
	if !webrtc.HardwareAES() {
		// Common on VPS plans that hide CPU flags from guests. The SFU then
		// prefers AES-CTR + HMAC-SHA1, the cheapest profile in software.
		logger.Warn("aes_hardware_missing",
			"effect", "media encryption runs in software and costs several times more CPU per packet")
	}
	// Every peer's ICE sockets ask for the same buffer and the kernel caps it
	// the same way, so one probe at startup tells what they all get.
	if size, err := webrtc.ICEUDPReadBuffer(); err != nil {
		logger.Warn("ice_udp_read_buffer_unknown", "error", err)
	} else {
		logger.Info("ice_udp_read_buffer", "requested", udpbuf.ReadBuffer, "reported", size)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	closeApp := func() {
		// Shutdown has begun: restore default signal handling so a second
		// SIGINT/SIGTERM force-quits instead of being swallowed.
		stop()
		app.Close()
		if err := relay.Close(); err != nil {
			logger.Warn("turn_server_close_failed", "error", err)
		}
	}
	if err := runHTTPServer(ctx, server, closeApp); err != nil {
		return err
	}
	logger.Info("server_stopped")
	return nil
}

func runHTTPServer(ctx context.Context, server *http.Server, closeApp func()) error {
	return runHTTPServerWithServe(ctx, server, closeApp, server.ListenAndServe)
}

func runHTTPServerWithServe(ctx context.Context, server *http.Server, closeApp func(), serve func() error) error {
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- serve()
	}()

	var runErr error
	serveFinished := false
	select {
	case err := <-serveErr:
		serveFinished = true
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("HTTP server failed: %w", err)
		}
	case <-ctx.Done():
	}

	closeApp()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("HTTP server shutdown failed: %w", err))
		if closeErr := server.Close(); closeErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("HTTP server close failed: %w", closeErr))
		}
	}

	// Shutdown closes the listener; collect an error if serving stopped at the
	// same time as the shutdown signal and the select chose the context branch.
	if !serveFinished {
		err := <-serveErr
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("HTTP server failed: %w", err))
		}
	}
	return runErr
}
