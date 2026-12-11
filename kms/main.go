package main

import (
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/brojyf/keysy/kms/internal/config"
	"github.com/brojyf/keysy/kms/internal/deks"
	"github.com/brojyf/keysy/kms/internal/health"
	"github.com/brojyf/keysy/kms/internal/kek"
	"github.com/gin-gonic/gin"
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
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.GET("/health", health.Get)
	handler := deks.Handler{
		Keyring: keyring,
		Limiter: rate.NewLimiter(deks.UnwrapRate, deks.UnwrapBurst),
		Logger:  slog.New(slog.NewJSONHandler(os.Stdout, nil)),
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
	log.Fatal(server.ListenAndServe())
}
