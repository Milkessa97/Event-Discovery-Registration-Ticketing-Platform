package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"event-platform/libs/config"
)

func TestLoad_DefaultsAndOverrides(t *testing.T) {
	t.Setenv("SERVICE_NAME", "")
	t.Setenv("HTTP_ADDR", ":8081")
	t.Setenv("GRPC_ADDR", ":9091")
	t.Setenv("DB_URL", "postgres://core_svc:pw@localhost:5432/core?sslmode=disable")
	t.Setenv("RABBITMQ_URL", "amqp://platform:pw@localhost:5672/")
	t.Setenv("TICKETING_GRPC_ADDR", "ticketing:9090")
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := config.Load("core")
	require.NoError(t, err)
	require.Equal(t, "core", cfg.ServiceName)
	require.Equal(t, ":8081", cfg.HTTPAddr)
	require.Equal(t, ":9091", cfg.GRPCAddr)
	require.Equal(t, "postgres://core_svc:pw@localhost:5432/core?sslmode=disable", cfg.DBURL)
	require.Equal(t, "amqp://platform:pw@localhost:5672/", cfg.RabbitMQURL)
	require.Equal(t, "ticketing:9090", cfg.TicketingGRPCAddr)
	require.Equal(t, "debug", cfg.LogLevel)
	require.NoError(t, cfg.RequireDB())
	require.NoError(t, cfg.RequireRabbitMQ())
}

func TestLoad_MissingServiceNameFails(t *testing.T) {
	t.Setenv("SERVICE_NAME", "   ")
	_, err := config.Load("  ")
	require.Error(t, err)
}

func TestRequireDB_And_RequireRabbitMQ_EmptyFail(t *testing.T) {
	t.Setenv("DB_URL", "")
	t.Setenv("RABBITMQ_URL", "")
	cfg, err := config.Load("core")
	require.NoError(t, err)
	require.Error(t, cfg.RequireDB())
	require.Error(t, cfg.RequireRabbitMQ())
}
