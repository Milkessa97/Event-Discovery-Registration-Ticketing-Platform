// Package platform wires core's database pool, gRPC client to ticketing, HTTP router,
// and graceful SIGTERM/SIGINT shutdown.
package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	corev1 "event-platform/gen/openapi/core/v1"
	openapiv1 "event-platform/gen/openapi/skeleton/v1"
	"event-platform/libs/authn"
	"event-platform/libs/config"
	"event-platform/libs/httpx"
	libsratelimit "event-platform/libs/ratelimit"
	authadapter "event-platform/services/core/internal/adapters/auth"
	httpv1 "event-platform/services/core/internal/adapters/http/v1"
	"event-platform/services/core/internal/adapters/mailer"
	"event-platform/services/core/internal/adapters/postgres"
	coreratelimit "event-platform/services/core/internal/adapters/ratelimit"
	"event-platform/services/core/internal/adapters/ticketing"
	"event-platform/services/core/internal/app"
)

// Run starts core's HTTP server until ctx is cancelled.
func Run(ctx context.Context, cfg config.ServiceConfig, logger *slog.Logger) error {
	if err := cfg.RequireDB(); err != nil {
		return err
	}
	if err := cfg.ValidateCoreAuthSecurity(); err != nil {
		return err
	}
	if cfg.TicketingGRPCAddr == "" {
		return fmt.Errorf("TICKETING_GRPC_ADDR is required for service %s", cfg.ServiceName)
	}

	pool, err := pgxpool.New(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("create postgres pool: %w", err)
	}
	defer pool.Close()

	// Internal Compose/Kubernetes traffic is plain gRPC inside the cluster network; TLS is added at ingress/mesh if needed.
	grpcConn, err := grpc.NewClient(cfg.TicketingGRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("create ticketing gRPC client: %w", err)
	}
	defer func() { _ = grpcConn.Close() }()

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return fmt.Errorf("configure trusted proxies: %w", err)
	}
	router.Use(httpx.CorrelationID())
	router.Use(httpx.Recovery(logger))
	router.Use(httpx.RequestLogger(logger))
	router.Use(httpx.MaxBodyBytes(1 << 20))
	router.GET("/healthz", httpx.Healthz())
	router.GET("/readyz", httpx.Readyz(func(checkCtx context.Context) error {
		return pool.Ping(checkCtx)
	}))

	pingUC := app.NewPingUseCase(ticketing.NewClient(grpcConn))
	emitUC := app.NewEmitPingEventUseCase(postgres.NewOutboxStore(pool))
	openapiv1.RegisterHandlers(router, httpv1.NewPingHandler(pingUC, emitUC, logger))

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
	coreHandler := httpv1.NewCoreHandler(authHandler, orgHandler)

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
