package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func Timeout() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		if c.Writer.Written() || c.Writer.Status() != http.StatusOK {
			return
		}
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			slog.ErrorContext(ctx, "request timed out", "error", ctx.Err())
			Error(c, http.StatusServiceUnavailable, "REQUEST_TIMEOUT", "The request took too long. Try again.")
		case errors.Is(ctx.Err(), context.Canceled):
			c.Status(499)
		}
	}
}
