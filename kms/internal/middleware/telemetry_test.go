package middleware

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTelemetryRecordsOnlySafeFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	router := gin.New()
	router.Use(Telemetry(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)), sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))))
	router.POST("/v0/unwrap", func(c *gin.Context) { c.Status(500) })
	request := httptest.NewRequest("POST", "/v0/unwrap?secret=1", nil)
	request.Header.Set("X-Internal-Key", "secret-key")
	request.Header.Set("X-Request-ID", "req-1")
	router.ServeHTTP(httptest.NewRecorder(), request)

	ended := spans.Ended()
	if len(ended) != 1 || ended[0].Name() != "POST /v0/unwrap" || ended[0].Status().Code != codes.Error {
		t.Fatalf("spans = %v", ended)
	}
	attrs := map[attribute.Key]attribute.Value{}
	for _, kv := range ended[0].Attributes() {
		attrs[kv.Key] = kv.Value
	}
	want := map[attribute.Key]attribute.Value{
		"http.request.method":       attribute.StringValue("POST"),
		"http.route":                attribute.StringValue("/v0/unwrap"),
		"http.response.status_code": attribute.IntValue(500),
		"request_id":                attribute.StringValue("req-1"),
	}
	if fmt.Sprint(attrs) != fmt.Sprint(want) {
		t.Fatalf("attributes = %v", attrs)
	}
	var metrics metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &metrics); err != nil || len(metrics.ScopeMetrics) != 1 {
		t.Fatalf("metrics = %+v, error = %v", metrics, err)
	}
}
