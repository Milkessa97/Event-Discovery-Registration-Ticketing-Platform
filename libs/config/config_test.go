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

func TestValidateCoreAuthSecurity(t *testing.T) {
	// Local allows dev fallbacks.
	t.Setenv("APP_ENV", "local")
	t.Setenv("AUTH_SECRET_PEPPER", "")
	t.Setenv("JWT_PRIVATE_KEY_B64", "")
	t.Setenv("COOKIE_SECURE", "")
	localCfg, err := config.Load("core")
	require.NoError(t, err)
	require.NoError(t, localCfg.ValidateCoreAuthSecurity())
	require.False(t, localCfg.CookieSecure)

	// Non-local must reject missing/dev pepper and missing JWT key.
	t.Setenv("APP_ENV", "production")
	prodBad, err := config.Load("core")
	require.NoError(t, err)
	require.True(t, prodBad.CookieSecure, "COOKIE_SECURE must default true outside local")
	require.Error(t, prodBad.ValidateCoreAuthSecurity())

	// Non-local rejects short pepper even with JWT key set.
	t.Setenv("AUTH_SECRET_PEPPER", "too-short")
	t.Setenv("JWT_PRIVATE_KEY_B64", "fake-b64")
	prodShortPepper, err := config.Load("core")
	require.NoError(t, err)
	require.Error(t, prodShortPepper.ValidateCoreAuthSecurity())

	// Non-local rejects COOKIE_SECURE=false.
	t.Setenv("AUTH_SECRET_PEPPER", "0123456789abcdef0123456789abcdef")
	t.Setenv("COOKIE_SECURE", "false")
	prodInsecureCookie, err := config.Load("core")
	require.NoError(t, err)
	require.Error(t, prodInsecureCookie.ValidateCoreAuthSecurity())

	// Valid production config passes.
	t.Setenv("COOKIE_SECURE", "true")
	prodOK, err := config.Load("core")
	require.NoError(t, err)
	require.NoError(t, prodOK.ValidateCoreAuthSecurity())

	// Ticketing QR key security validation.
	t.Setenv("APP_ENV", "local")
	t.Setenv("QR_SIGNING_PRIVATE_KEY_B64", "")
	tLocal, err := config.Load("ticketing")
	require.NoError(t, err)
	require.NoError(t, tLocal.ValidateTicketingQRSecurity())

	t.Setenv("APP_ENV", "production")
	tProdBad, err := config.Load("ticketing")
	require.NoError(t, err)
	require.Error(t, tProdBad.ValidateTicketingQRSecurity())

	t.Setenv("QR_SIGNING_PRIVATE_KEY_B64", "fake-qr-key")
	tProdOK, err := config.Load("ticketing")
	require.NoError(t, err)
	require.NoError(t, tProdOK.ValidateTicketingQRSecurity())
}
