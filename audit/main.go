package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/brojyf/keysy/audit/internal/config"
	"github.com/brojyf/keysy/audit/internal/consumer"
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
	if err := router.SetTrustedProxies(nil); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr: ":" + port, Handler: router, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	go func() {
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	consumer.Consumer{Client: client, Store: database, Logger: logger, Backoff: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}}.Run(ctx)
	// s6 stops the collector 10 s after SIGTERM, so every step shares one 9 s deadline.
	// Leaving the group and stopping HTTP get at most 6 s, which leaves time to send telemetry.
	deadline, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	stopCtx, stopCancel := context.WithTimeout(deadline, 6*time.Second)
	defer stopCancel()
	_ = client.LeaveGroupContext(stopCtx)
	client.Close()
	_ = server.Shutdown(stopCtx)
	if err := shutdown(deadline); err != nil {
		logger.WarnContext(deadline, "telemetry shutdown failed", "error", err)
	}
}
