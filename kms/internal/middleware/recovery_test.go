package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestRecoveryRecordsTelemetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	router := gin.New()
	router.Use(Telemetry(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)), sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))), Recovery(logger))
	router.POST("/v0/unwrap", func(c *gin.Context) { panic("handler failed") })
	request := httptest.NewRequest("POST", "/v0/unwrap?secret=query-secret", nil)
	request.Header.Set("X-Internal-Key", "secret-key")
	request.Header.Set("X-Request-ID", "req-1")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 500 || !strings.Contains(response.Body.String(), `"code":"INTERNAL_ERROR"`) {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	ended := spans.Ended()
	if len(ended) != 1 || ended[0].Name() != "POST /v0/unwrap" || ended[0].Status().Code != codes.Error {
		t.Fatalf("spans = %v", ended)
	}
	var metrics metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &metrics); err != nil || len(metrics.ScopeMetrics) != 1 {
		t.Fatalf("metrics = %+v, error = %v", metrics, err)
	}
	if strings.Contains(output.String(), "secret-key") || strings.Contains(output.String(), "query-secret") {
		t.Fatal("logged request secrets")
	}
	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["level"] != "ERROR" || entry["msg"] != "panic recovered" || entry["request_id"] != "req-1" || entry["method"] != "POST" || entry["route"] != "/v0/unwrap" || entry["panic"] != "handler failed" || entry["stack"] == "" || entry["stack"] == nil {
		t.Fatalf("recovery log = %v", entry)
	}
}
