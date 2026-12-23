package consumer

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/brojyf/keysy/notify/internal/resend"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type tracedHandler struct {
	slog.Handler
	traced *bool
}

func (h tracedHandler) Handle(ctx context.Context, record slog.Record) error {
	*h.traced = trace.SpanContextFromContext(ctx).IsValid()
	return h.Handler.Handle(ctx, record)
}

func TestHandleRecordsOneSpan(t *testing.T) {
	for _, test := range []struct {
		name     string
		failures []error
		status   codes.Code
		reason   string
	}{
		{"sent", nil, codes.Unset, ""},
		{"dropped", []error{&resend.Error{Status: 422, Name: "validation_error"}}, codes.Error, "validation_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			t.Cleanup(func() { otel.SetTracerProvider(previous) })
			var logs bytes.Buffer
			var traced bool
			c := Consumer{Sender: &fakeSender{failures: test.failures}, Logger: slog.New(tracedHandler{slog.NewJSONHandler(&logs, nil), &traced}), Now: time.Now}
			c.handle(context.Background(), &kgo.Record{Topic: "keysy.email", Partition: 2, Offset: 7, Timestamp: time.Now(), Headers: []kgo.RecordHeader{{Key: "id", Value: []byte("event")}}, Value: []byte(`{"to":"alice@example.com","template":{"id":"welcome"}}`)})
			ended := spans.Ended()
			if len(ended) != 1 || ended[0].Name() != "process keysy.email" || ended[0].SpanKind() != trace.SpanKindConsumer {
				t.Fatalf("spans = %v", ended)
			}
			if got := ended[0].Status(); got.Code != test.status || got.Description != test.reason {
				t.Fatalf("status = %v", got)
			}
			attrs := fmt.Sprint(ended[0].Attributes())
			if !strings.Contains(attrs, "event") || !strings.Contains(attrs, "welcome") || strings.Contains(attrs, "alice@example.com") {
				t.Fatalf("attributes = %s", attrs)
			}
			if !traced {
				t.Fatalf("log has no span context: %s", logs.String())
			}
		})
	}
}
