package main

import (
	"context"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/brojyf/keysy/kms/internal/config"
	"github.com/brojyf/keysy/kms/internal/deks"
	"github.com/brojyf/keysy/kms/internal/health"
	"github.com/brojyf/keysy/kms/internal/kek"
	"github.com/brojyf/keysy/kms/internal/middleware"
	"github.com/brojyf/keysy/kms/internal/telemetry"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"golang.org/x/time/rate"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	// Fail at startup on a bad KEK, not on the first request.
	keyring, err := kek.New(c.KEK)
	if err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopTelemetry, err := telemetry.Start(ctx, "keysy-kms")
	if err != nil {
		log.Fatal("telemetry initialization failed")
	}
	logger := slog.New(slog.NewMultiHandler(slog.NewJSONHandler(os.Stdout, nil), otelslog.NewHandler("github.com/brojyf/keysy/kms")))
	slog.SetDefault(logger)
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(middleware.Telemetry(otel.GetTracerProvider(), otel.GetMeterProvider()))
	router.GET("/health", health.Get)
	handler := deks.Handler{
		Keyring: keyring,
		Limiter: rate.NewLimiter(deks.UnwrapRate, deks.UnwrapBurst),
		Logger:  logger,
		Key:     c.InternalKey,
	}
	v0 := router.Group("/v0", handler.RequireKey)
	v0.POST("/wrap", handler.Wrap)
	v0.POST("/unwrap", handler.Unwrap)
	if err := router.SetTrustedProxies(nil); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr: net.JoinHostPort(os.Getenv("HOST"), port), Handler: router, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	go func() {
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	// s6 stops the collector 10 s after SIGTERM, so finish within 9 s:
	// stop HTTP within 6 s, close what is left, then send the buffered logs.
	deadline, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	stopCtx, stopCancel := context.WithTimeout(deadline, 6*time.Second)
	defer stopCancel()
	if err := server.Shutdown(stopCtx); err != nil {
		logger.WarnContext(deadline, "http shutdown timed out; closing connections", "error", err)
		_ = server.Close()
	}
	if err := stopTelemetry(deadline); err != nil {
		logger.WarnContext(deadline, "telemetry shutdown failed", "error", err)
	}
}
