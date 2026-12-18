// Package platform wires ticketing's database pool, HTTP health endpoints, gRPC server,
// and graceful SIGTERM/SIGINT shutdown.
package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	health "google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/authn"
	"event-platform/libs/config"
	"event-platform/libs/httpx"
	httpv1 "event-platform/services/ticketing/internal/adapters/http/v1"
	"event-platform/services/ticketing/internal/adapters/postgres"
	"event-platform/services/ticketing/internal/app"
)

// Run starts ticketing's HTTP REST server and internal gRPC server until ctx is cancelled.
func Run(ctx context.Context, cfg config.ServiceConfig, logger *slog.Logger) error {
	if err := cfg.RequireDB(); err != nil {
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
	router.Use(httpx.Recovery(logger))
	router.Use(httpx.RequestLogger(logger))
	router.Use(httpx.MaxBodyBytes(1 << 20))
	router.GET("/healthz", httpx.Healthz())
	router.GET("/readyz", httpx.Readyz(func(checkCtx context.Context) error {
		return pool.Ping(checkCtx)
	}))

	jwksVerifier := authn.NewJWKSVerifier(cfg.CoreJWKSURL, authn.DefaultIssuer, authn.DefaultAudience)
	store := postgres.NewStore(pool)
	catalogCfg := app.CatalogConfig{AllowPaidTickets: false}
	catalogUC := app.NewCatalogUseCase(store, store, catalogCfg)
	regsUC := app.NewRegistrationUseCase(store, store, app.NoopTicketTokenSigner{}, catalogCfg)
	handler := httpv1.NewTicketingHandler(catalogUC, regsUC, logger)

	ticketingv1.RegisterHandlersWithOptions(router, handler, ticketingv1.GinServerOptions{
		Middlewares: []ticketingv1.MiddlewareFunc{
			ticketingv1.MiddlewareFunc(authn.OptionalAuth(jwksVerifier)),
		},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc %s: %w", cfg.GRPCAddr, err)
	}

	grpcSrv := grpc.NewServer()
	// Register standard gRPC health service so Compose/K8s probes stay healthy before P1.4/P1.5 ticketing RPCs are wired.
	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcSrv, healthSrv)

	errCh := make(chan error, 2)
	go func() {
		logger.Info("http server listening", slog.String("addr", cfg.HTTPAddr))
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()
	go func() {
		logger.Info("grpc server listening", slog.String("addr", cfg.GRPCAddr))
		if err := grpcSrv.Serve(lis); err != nil {
			errCh <- fmt.Errorf("grpc server: %w", err)
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down ticketing servers")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// Gracefully stop gRPC with a bounded fallback so stuck streams don't hang SIGTERM forever.
		grpcDone := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(grpcDone)
		}()
		select {
		case <-grpcDone:
		case <-shutdownCtx.Done():
			grpcSrv.Stop()
		}

		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("http shutdown: %w", err)
		}
		return nil
	case err := <-errCh:
		grpcSrv.Stop()
		return err
	}
}
