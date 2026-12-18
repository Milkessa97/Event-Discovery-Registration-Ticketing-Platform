// Package platform wires core's database pool, Redis rate limiter, upload storage,
// HTTP router, and graceful SIGTERM/SIGINT shutdown.
package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/authn"
	"event-platform/libs/config"
	"event-platform/libs/httpx"
	libsratelimit "event-platform/libs/ratelimit"
	authadapter "event-platform/services/core/internal/adapters/auth"
	httpv1 "event-platform/services/core/internal/adapters/http/v1"
	"event-platform/services/core/internal/adapters/mailer"
	"event-platform/services/core/internal/adapters/postgres"
	coreratelimit "event-platform/services/core/internal/adapters/ratelimit"
	"event-platform/services/core/internal/adapters/storage"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

// Run starts core's HTTP server until ctx is cancelled.
func Run(ctx context.Context, cfg config.ServiceConfig, logger *slog.Logger) error {
	if err := cfg.RequireDB(); err != nil {
		return err
	}
	if err := cfg.ValidateCoreAuthSecurity(); err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("create postgres pool: %w", err)
	}
	defer pool.Close()

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	router.Use(httpx.CorrelationID())
	router.Use(httpx.CORS(cfg.AllowedOrigins))
	router.Use(httpx.Recovery(logger))
	router.Use(httpx.RequestLogger(logger))
	// Bound normal JSON requests to 1 MiB, while allowing up to 5 MiB binary PUTs on signed local uploads.
	router.Use(func(c *gin.Context) {
		limit := int64(1 << 20)
		if c.Request.Method == http.MethodPut && strings.HasPrefix(c.Request.URL.Path, "/v1/uploads/local/") {
			limit = domain.MaxUploadBytes + 4096
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	})
	router.GET("/healthz", httpx.Healthz())
	router.GET("/readyz", httpx.Readyz(func(checkCtx context.Context) error {
		return pool.Ping(checkCtx)
	}))

	tokenSvc, err := authadapter.NewEdDSATokenService(cfg.AppEnv, cfg.JWTKeyID, cfg.JWTPrivateKeyB64, authadapter.DefaultAccessTokenTTL)
	if err != nil {
		return fmt.Errorf("init token service: %w", err)
	}

	var limiter app.RateLimiter
	if cfg.RedisAddr != "" {
		redisClient := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
		defer func() { _ = redisClient.Close() }()
		limiter = coreratelimit.NewRedisAdapter(libsratelimit.NewRedisLimiter(redisClient))
	}

	authStore := postgres.NewAuthStore(pool)
	smtpMailer := mailer.NewSMTPMailer(mailer.SMTPConfig{
		Host: cfg.SMTPHost,
		Port: cfg.SMTPPort,
		User: cfg.SMTPUser,
		Pass: cfg.SMTPPass,
		From: cfg.SMTPFrom,
	})
	googleVerifier := authadapter.NewGoogleOIDCVerifier(cfg.GoogleClientID)
	authUC := app.NewAuthUseCase(authStore, authStore, smtpMailer, googleVerifier, tokenSvc, limiter, app.AuthConfig{
		SecretPepper: cfg.AuthSecretPepper,
		Logger:       logger,
	})

	localVerifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, tokenSvc.PublicKeys())
	authHandler := httpv1.NewAuthHandler(authUC, logger, cfg.CookieSecure, cfg.AllowedOrigins)

	orgStore := postgres.NewOrgStore(pool)
	orgUC := app.NewOrgUseCase(orgStore, orgStore, smtpMailer, limiter, app.OrgConfig{
		SecretPepper: cfg.AuthSecretPepper,
		AppBaseURL:   cfg.AppBaseURL,
		Logger:       logger,
	})
	orgHandler := httpv1.NewOrgHandler(orgUC, logger)

	eventStore := postgres.NewEventStore(pool)
	eventUC := app.NewEventUseCase(eventStore, eventStore, orgUC, app.EventConfig{
		AppBaseURL: cfg.AppBaseURL,
		Limiter:    limiter,
		Logger:     logger,
	})
	localUploadStorage := storage.NewLocalPresignStorage(cfg.UploadDir, cfg.PublicBaseURL, cfg.AuthSecretPepper)
	uploadUC := app.NewUploadUseCase(localUploadStorage, limiter, app.UploadConfig{
		Logger: logger,
	})
	eventHandler := httpv1.NewEventHandler(eventUC, uploadUC, localUploadStorage, logger)
	coreHandler := httpv1.NewCoreHandler(authHandler, orgHandler, eventHandler)

	corev1.RegisterHandlersWithOptions(router, coreHandler, corev1.GinServerOptions{
		Middlewares: []corev1.MiddlewareFunc{
			corev1.MiddlewareFunc(authn.OptionalAuth(localVerifier)),
		},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", slog.String("addr", cfg.HTTPAddr))
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down core server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("http shutdown: %w", err)
		}
		return nil
	case err := <-errCh:
		return err
	}
}
