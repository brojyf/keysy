package outbox

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/brojyf/keysy/notify/internal/resend"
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

func (h tracedHandler) Handle(ctx context.Context, _ slog.Record) error {
	*h.traced = trace.SpanContextFromContext(ctx).IsValid()
	return nil
}

func (h tracedHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func TestDeliverNextRecordsOneSpanPostgres(t *testing.T) {
	db := openDB(t)
	for _, tc := range []struct {
		name    string
		sendErr error
		status  codes.Code
		reason  string
	}{
		{"sent", nil, codes.Unset, ""},
		{"failed", &resend.Error{Status: 422, Name: "validation_error"}, codes.Error, "http_422_validation_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spans := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
			t.Cleanup(func() { otel.SetTracerProvider(previous) })
			exec(t, db, `TRUNCATE public.outbox`)
			queue(t, db, firstID, payload, 0, 0)
			var traced bool
			worker := Worker{Store: Store{DB: db}, Sender: &fakeSender{send: failWith(tc.sendErr)}, Logger: slog.New(tracedHandler{slog.NewJSONHandler(io.Discard, nil), &traced})}
			worker.deliverNext(t.Context())
			worker.deliverNext(t.Context())
			ended := spans.Ended()
			if len(ended) != 1 || ended[0].Name() != "process outbox email" || ended[0].SpanKind() != trace.SpanKindConsumer {
				t.Fatalf("spans = %v", ended)
			}
			if got := ended[0].Status(); got.Code != tc.status || got.Description != tc.reason {
				t.Fatalf("status = %v", got)
			}
			attrs := fmt.Sprint(ended[0].Attributes())
			if !strings.Contains(attrs, firstID) || !strings.Contains(attrs, "welcome") || strings.Contains(attrs, "alice@example.com") {
				t.Fatalf("attributes = %s", attrs)
			}
			if !traced {
				t.Fatal("log has no span context")
			}
		})
	}
}
