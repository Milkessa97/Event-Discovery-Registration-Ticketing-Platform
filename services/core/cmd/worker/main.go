// Package main starts core's background worker (outbox relay).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"event-platform/libs/config"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/platform"
)

func main() {
	cfg, err := config.Load("core-worker")
	if err != nil {
		slog.Error("load config failed", slog.Any("error", err))
		os.Exit(1)
	}

	logger := logging.New(cfg.ServiceName, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := platform.RunWorker(ctx, cfg, logger); err != nil {
		logger.Error("core worker exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
