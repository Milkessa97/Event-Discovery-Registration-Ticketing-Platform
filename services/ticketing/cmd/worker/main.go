// Package main starts ticketing's background worker (RabbitMQ inbox consumer).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"event-platform/libs/config"
	"event-platform/libs/logging"
	"event-platform/services/ticketing/internal/platform"
)

func main() {
	cfg, err := config.Load("ticketing-worker")
	if err != nil {
		slog.Error("load config failed", slog.Any("error", err))
		os.Exit(1)
	}

	logger := logging.New(cfg.ServiceName, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := platform.RunWorker(ctx, cfg, logger); err != nil {
		logger.Error("ticketing worker exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
