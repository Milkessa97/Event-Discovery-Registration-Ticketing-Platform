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
	AppEnv            string
	ServiceName       string
	HTTPAddr          string
	GRPCAddr          string
	DBURL             string
	RabbitMQURL       string
	RedisAddr         string
	TicketingGRPCAddr string
	CoreJWKSURL       string
	SMTPHost          string
	SMTPPort          string
	SMTPUser          string
	SMTPPass          string
	SMTPFrom          string
	AuthSecretPepper  string
	JWTPrivateKeyB64       string
	JWTKeyID                string
	QRSigningPrivateKeyB64  string
	QRSigningKeyID          string
	GoogleClientID          string
	CookieSecure      bool
	AppBaseURL        string
	PublicBaseURL     string
	UploadDir         string
	AllowedOrigins    []string
	TrustedProxies    []string
	LogLevel          string
}

const devInsecurePepper = "dev-only-insecure-pepper-change-in-prod"

// Load reads ServiceConfig from environment variables with safe local defaults.
// Call RequireDB or RequireRabbitMQ in the service entrypoint for values that must be set.
func Load(defaultServiceName string) (ServiceConfig, error) {
	serviceName := envOrDefault("SERVICE_NAME", defaultServiceName)
	if strings.TrimSpace(serviceName) == "" {
		return ServiceConfig{}, fmt.Errorf("SERVICE_NAME must not be empty")
	}

	appEnv := envOrDefault("APP_ENV", "local")
	cookieSecureDefault := "false"
	defaultOrigins := "http://localhost:3000,http://127.0.0.1:3000,http://localhost:8080,http://127.0.0.1:8080"
	defaultProxies := "127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8,192.168.0.0/16"
	if appEnv != "local" {
		cookieSecureDefault = "true"
		defaultOrigins = ""
		defaultProxies = ""
	}

	return ServiceConfig{
		AppEnv:            appEnv,
		ServiceName:       serviceName,
		HTTPAddr:          envOrDefault("HTTP_ADDR", ":8080"),
		GRPCAddr:          envOrDefault("GRPC_ADDR", ":9090"),
		DBURL:             strings.TrimSpace(os.Getenv("DB_URL")),
		RabbitMQURL:       strings.TrimSpace(os.Getenv("RABBITMQ_URL")),
		RedisAddr:         strings.TrimSpace(os.Getenv("REDIS_ADDR")),
		TicketingGRPCAddr: strings.TrimSpace(os.Getenv("TICKETING_GRPC_ADDR")),
		CoreJWKSURL:       envOrDefault("CORE_JWKS_URL", "http://core:8080/.well-known/jwks.json"),
		SMTPHost:          strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPPort:          envOrDefault("SMTP_PORT", "1025"),
		SMTPUser:          strings.TrimSpace(os.Getenv("SMTP_USER")),
		SMTPPass:          os.Getenv("SMTP_PASS"),
		SMTPFrom:          envOrDefault("SMTP_FROM", "no-reply@events.local"),
		AuthSecretPepper:  envOrDefault("AUTH_SECRET_PEPPER", devInsecurePepper),
		JWTPrivateKeyB64:       strings.TrimSpace(os.Getenv("JWT_PRIVATE_KEY_B64")),
		JWTKeyID:                envOrDefault("JWT_KEY_ID", "core-ed25519-1"),
		QRSigningPrivateKeyB64: strings.TrimSpace(os.Getenv("QR_SIGNING_PRIVATE_KEY_B64")),
		QRSigningKeyID:          envOrDefault("QR_SIGNING_KEY_ID", "qr-ed25519-1"),
		GoogleClientID:          strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		CookieSecure:      strings.EqualFold(envOrDefault("COOKIE_SECURE", cookieSecureDefault), "true"),
		AppBaseURL:        envOrDefault("APP_BASE_URL", "http://localhost:3000"),
		PublicBaseURL:     envOrDefault("PUBLIC_BASE_URL", "http://localhost:8080"),
		UploadDir:         envOrDefault("UPLOAD_DIR", "./tmp/uploads"),
		AllowedOrigins:    splitCSV(envOrDefault("ALLOWED_ORIGINS", defaultOrigins)),
		TrustedProxies:    splitCSV(envOrDefault("TRUSTED_PROXIES", defaultProxies)),
		LogLevel:          envOrDefault("LOG_LEVEL", "info"),
	}, nil
}

// ValidateCoreAuthSecurity fails fast outside APP_ENV=local when dev secrets or insecure
// cookie defaults are left active.
func (c ServiceConfig) ValidateCoreAuthSecurity() error {
	if c.AppEnv == "local" {
		return nil
	}
	if len(c.AuthSecretPepper) < 32 || c.AuthSecretPepper == devInsecurePepper {
		return fmt.Errorf("AUTH_SECRET_PEPPER must be a random secret (>= 32 chars) outside APP_ENV=local")
	}
	if c.JWTPrivateKeyB64 == "" {
		return fmt.Errorf("JWT_PRIVATE_KEY_B64 is required outside APP_ENV=local")
	}
	if !c.CookieSecure {
		return fmt.Errorf("COOKIE_SECURE must be true outside APP_ENV=local")
	}
	return nil
}

// ValidateTicketingQRSecurity fails fast outside APP_ENV=local when QR_SIGNING_PRIVATE_KEY_B64 is unset.
func (c ServiceConfig) ValidateTicketingQRSecurity() error {
	if c.AppEnv == "local" {
		return nil
	}
	if c.QRSigningPrivateKeyB64 == "" {
		return fmt.Errorf("QR_SIGNING_PRIVATE_KEY_B64 is required outside APP_ENV=local")
	}
	if c.QRSigningKeyID == "" {
		return fmt.Errorf("QR_SIGNING_KEY_ID is required outside APP_ENV=local")
	}
	return nil
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// RequireDB validates that DB_URL is configured before a service opens its database pool.
func (c ServiceConfig) RequireDB() error {
	if c.DBURL == "" {
		return fmt.Errorf("DB_URL is required for service %s", c.ServiceName)
	}
	return nil
}

// RequireRabbitMQ validates that RABBITMQ_URL is configured before a worker connects to the broker.
func (c ServiceConfig) RequireRabbitMQ() error {
	if c.RabbitMQURL == "" {
		return fmt.Errorf("RABBITMQ_URL is required for service %s", c.ServiceName)
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
