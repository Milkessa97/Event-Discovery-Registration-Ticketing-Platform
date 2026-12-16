// Package main starts the core HTTP API server process.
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
	cfg, err := config.Load("core")
	if err != nil {
		slog.Error("load config failed", slog.Any("error", err))
		os.Exit(1)
	}

	logger := logging.New(cfg.ServiceName, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := platform.Run(ctx, cfg, logger); err != nil {
		logger.Error("core server exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
