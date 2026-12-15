// Package config loads typed runtime configuration from environment variables.
// Keeping env parsing in one place prevents scattered os.Getenv calls across services.
package config

import (
	"fmt"
	"os"
	"strings"
)

// ServiceConfig holds the common technical settings shared by Go API services.
type ServiceConfig struct {
	ServiceName       string
	HTTPAddr          string
	GRPCAddr          string
	DBURL             string
	TicketingGRPCAddr string
	LogLevel          string
}

// Load reads ServiceConfig from environment variables with safe local defaults.
// Call RequireDB or RequireTicketingGRPC in the service entrypoint for values that must be set.
func Load(defaultServiceName string) (ServiceConfig, error) {
	serviceName := envOrDefault("SERVICE_NAME", defaultServiceName)
	if strings.TrimSpace(serviceName) == "" {
		return ServiceConfig{}, fmt.Errorf("SERVICE_NAME must not be empty")
	}

	return ServiceConfig{
		ServiceName:       serviceName,
		HTTPAddr:          envOrDefault("HTTP_ADDR", ":8080"),
		GRPCAddr:          envOrDefault("GRPC_ADDR", ":9090"),
		DBURL:             strings.TrimSpace(os.Getenv("DB_URL")),
		TicketingGRPCAddr: strings.TrimSpace(os.Getenv("TICKETING_GRPC_ADDR")),
		LogLevel:          envOrDefault("LOG_LEVEL", "info"),
	}, nil
}

// RequireDB validates that DB_URL is configured before a service opens its database pool.
func (c ServiceConfig) RequireDB() error {
	if c.DBURL == "" {
		return fmt.Errorf("DB_URL is required for service %s", c.ServiceName)
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
