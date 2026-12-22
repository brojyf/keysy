package deks

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/brojyf/keysy/kms/internal/kek"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const (
	MaxItems     = 1000
	MaxBodyBytes = 256 << 10
	UnwrapRate   = 100
	UnwrapBurst  = 2000
)

type Handler struct {
	Keyring *kek.Keyring
	Limiter *rate.Limiter
	Logger  *slog.Logger
	Key     string
}

type wrapRequest struct {
	Items []struct {
		DEK []byte `json:"dek"`
		AAD string `json:"aad"`
	} `json:"items"`
}

type wrappedItem struct {
	WrappedDEK []byte `json:"wrapped_dek"`
}

type unwrapRequest struct {
	Items []struct {
		WrappedDEK []byte `json:"wrapped_dek"`
		AAD        string `json:"aad"`
	} `json:"items"`
}

type itemError struct {
	Code string `json:"code"`
}

type unwrappedItem struct {
	DEK   []byte     `json:"dek,omitempty"`
	Error *itemError `json:"error,omitempty"`
}

func (h Handler) RequireKey(c *gin.Context) {
	if h.Key == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Key")), []byte(h.Key)) != 1 {
		h.fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "Use a valid internal key.")
		return
	}
	c.Next()
}

func (h Handler) Wrap(c *gin.Context) {
	start := time.Now()
	var request wrapRequest
	if !h.decode(c, &request) || !h.checkCount(c, len(request.Items)) {
		return
	}
	items := make([]wrappedItem, len(request.Items))
	for i, item := range request.Items {
		sealed, err := h.Keyring.SealDEK(item.DEK, []byte(item.AAD))
		if err != nil {
			h.fail(c, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("Item %d: use a 32-byte DEK and a non-empty AAD.", i), "error", err)
			return
		}
		items[i] = wrappedItem{WrappedDEK: sealed}
	}
	h.Logger.InfoContext(c.Request.Context(), "kms wrap", "request_id", requestID(c), "items", len(items), "duration_ms", time.Since(start).Milliseconds())
	respond(c, items)
}

func (h Handler) Unwrap(c *gin.Context) {
	start := time.Now()
	var request unwrapRequest
	if !h.decode(c, &request) || !h.checkCount(c, len(request.Items)) {
		return
	}
	for i, item := range request.Items {
		if item.AAD == "" {
			h.fail(c, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("Item %d: AAD is required.", i))
			return
		}
	}
	now := time.Now()
	if !h.Limiter.AllowN(now, len(request.Items)) {
		missing := float64(len(request.Items)) - h.Limiter.TokensAt(now)
		seconds := math.Ceil(missing / float64(h.Limiter.Limit()))
		c.Header("Retry-After", strconv.Itoa(max(1, int(seconds))))
		h.fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "Too many DEKs. Retry later.", "items", len(request.Items))
		return
	}
	items := make([]unwrappedItem, len(request.Items))
	failed := 0
	var firstErr error
	for i, item := range request.Items {
		dek, err := h.Keyring.OpenDEK(item.WrappedDEK, []byte(item.AAD))
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = err
			}
			items[i] = unwrappedItem{Error: &itemError{Code: "OPEN_FAILED"}}
			continue
		}
		items[i] = unwrappedItem{DEK: dek}
	}
	attrs := []any{"request_id", requestID(c), "items", len(items), "failed", failed, "duration_ms", time.Since(start).Milliseconds()}
	if failed > 0 {
		h.Logger.WarnContext(c.Request.Context(), "kms unwrap", append(attrs, "first_error", firstErr)...)
	} else {
		h.Logger.InfoContext(c.Request.Context(), "kms unwrap", attrs...)
	}
	respond(c, items)
}

func (h Handler) decode(c *gin.Context, v any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBodyBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			h.fail(c, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", fmt.Sprintf("Send at most %d bytes.", MaxBodyBytes))
			return false
		}
		h.fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Send a JSON body with base64 values.")
		return false
	}
	if err := json.Unmarshal(body, v); err != nil {
		h.fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Send a JSON body with base64 values.")
		return false
	}
	return true
}

func (h Handler) checkCount(c *gin.Context, n int) bool {
	if n == 0 || n > MaxItems {
		h.fail(c, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("Send 1 to %d items.", MaxItems))
		return false
	}
	return true
}

func (h Handler) fail(c *gin.Context, status int, code, message string, attrs ...any) {
	attrs = append([]any{"request_id", requestID(c), "path", c.FullPath(), "status", status, "reason", message}, attrs...)
	h.Logger.WarnContext(c.Request.Context(), "kms request rejected", attrs...)
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}

func respond(c *gin.Context, items any) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func requestID(c *gin.Context) string {
	return c.GetHeader("X-Request-ID")
}
