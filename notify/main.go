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

	"github.com/brojyf/keysy/notify/internal/config"
	"github.com/brojyf/keysy/notify/internal/outbox"
	"github.com/brojyf/keysy/notify/internal/resend"
	"github.com/brojyf/keysy/notify/internal/telemetry"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdown, err := telemetry.Start(ctx, "keysy-notify")
	if err != nil {
		log.Fatal("telemetry initialization failed")
	}
	logger := slog.New(slog.NewMultiHandler(slog.NewJSONHandler(os.Stdout, nil), otelslog.NewHandler("github.com/brojyf/keysy/notify")))
	slog.SetDefault(logger)
	db, err := gorm.Open(postgres.Open(c.DatabaseURL), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent), DisableAutomaticPing: true})
	if err != nil {
		log.Fatal("database initialization failed")
	}
	outbox.Worker{
		Store:  outbox.Store{DB: db},
		Sender: resend.Client{BaseURL: resend.BaseURL, APIKey: c.ResendAPIKey, HTTP: &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 10 * time.Second}},
		Logger: logger,
	}.Run(ctx)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := shutdown(shutdownCtx); err != nil {
		logger.Warn("telemetry shutdown failed", "error", err)
	}
}
