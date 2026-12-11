package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/brojyf/keysy/kms/internal/config"
	"github.com/brojyf/keysy/kms/internal/health"
	"github.com/brojyf/keysy/kms/internal/kek"
	"github.com/gin-gonic/gin"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	// Fail at startup on a bad KEK, not on the first request.
	if _, err := kek.New(c.KEK, c.KEKPrevious); err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.GET("/health", health.Get)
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
