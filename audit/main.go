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

	"github.com/brojyf/keysy/audit/internal/config"
	"github.com/brojyf/keysy/audit/internal/consumer"
	"github.com/brojyf/keysy/audit/internal/events"
	"github.com/brojyf/keysy/audit/internal/health"
	"github.com/brojyf/keysy/audit/internal/store"
	"github.com/brojyf/keysy/audit/internal/telemetry"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/bridges/otelslog"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	signaledAt := make(chan time.Time, 1)
	context.AfterFunc(ctx, func() { signaledAt <- time.Now() })
	shutdown, err := telemetry.Start(ctx, "keysy-audit")
	if err != nil {
		log.Fatal("telemetry initialization failed")
	}
	logger := slog.New(slog.NewMultiHandler(slog.NewJSONHandler(os.Stdout, nil), otelslog.NewHandler("github.com/brojyf/keysy/audit")))
	slog.SetDefault(logger)
	database, err := store.Open(ctx, c.DatabaseURL)
	if err != nil {
		log.Fatal("database initialization failed")
	}
	client, err := consumer.NewKafkaClient(c)
	if err != nil {
		log.Fatal("Kafka client initialization failed")
	}
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.GET("/health", health.Get)
	router.GET("/v0/orgs/:orgId/events", (events.Handler{Store: database, Logger: logger, Key: c.InternalKey}).Get)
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
	consumer.Consumer{Client: client, Store: database, Logger: logger, Backoff: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}, InsertTimeout: 5 * time.Second}.Run(ctx)
	// s6 stops the collector 10 s after SIGTERM, so every step shares one deadline, 9 s after the signal.
	// Leaving the group and stopping HTTP get at most 6 s, which leaves time to send telemetry.
	stop() // Run returns only after the signal, so this keeps the signal time.
	at := <-signaledAt
	deadline, cancel := context.WithDeadline(context.Background(), at.Add(9*time.Second))
	defer cancel()
	stopCtx, stopCancel := context.WithDeadline(deadline, at.Add(6*time.Second))
	defer stopCancel()
	_ = client.LeaveGroupContext(stopCtx)
	// Close has no context and can keep waiting for Kafka, so stop waiting at the stop deadline.
	closed := make(chan struct{})
	go func() { client.Close(); close(closed) }()
	select {
	case <-closed:
	case <-stopCtx.Done():
	}
	_ = server.Shutdown(stopCtx)
	if err := shutdown(deadline); err != nil {
		logger.WarnContext(deadline, "telemetry shutdown failed", "error", err)
	}
}
