package outbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/brojyf/keysy/notify/internal/resend"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	pollInterval    = time.Second
	claimErrorDelay = 30 * time.Second
	deliveryTimeout = 25 * time.Second
)

type Sender interface {
	Send(context.Context, string, resend.Email) error
}

type Worker struct {
	Store  Store
	Sender Sender
	Logger *slog.Logger
}

func (w Worker) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(w.deliverNext(ctx))
	}
}

func (w Worker) deliverNext(parent context.Context) time.Duration {
	ctx, cancel := context.WithTimeout(parent, deliveryTimeout)
	defer cancel()
	row, found, err := w.Store.Claim(ctx)
	if err != nil {
		if parent.Err() == nil {
			w.Logger.ErrorContext(ctx, "notify outbox failed", "operation", "claim", "error", err)
		}
		return claimErrorDelay
	}
	if !found {
		return pollInterval
	}
	ctx, span := otel.Tracer("github.com/brojyf/keysy/notify/internal/outbox").Start(ctx, "process outbox email", trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(
		attribute.String("event_id", row.EventID), attribute.Int("attempts", row.Attempts)))
	defer span.End()
	logger := w.Logger.With("event_id", row.EventID, "attempts", row.Attempts)

	finish := func(operation string, err error) time.Duration {
		if err != nil && parent.Err() == nil {
			span.SetStatus(codes.Error, operation)
			logger.ErrorContext(ctx, "notify outbox failed", "operation", operation, "error", err)
		}
		if err != nil {
			return pollInterval
		}
		return 0
	}
	fail := func(reason string) time.Duration {
		span.SetStatus(codes.Error, reason)
		logger.ErrorContext(ctx, "notify email failed", "reason", reason)
		return finish("fail", w.Store.Fail(ctx, row.EventID, reason))
	}

	if row.Expired {
		return fail("expired")
	}
	var email resend.Email
	if json.Unmarshal(row.Payload, &email) != nil || email.To == "" || email.Template.ID == "" {
		return fail("invalid_payload")
	}
	logger = logger.With("template", email.Template.ID)
	span.SetAttributes(attribute.String("template", email.Template.ID))

	err = w.Sender.Send(ctx, row.EventID, email)
	if err == nil {
		logger.InfoContext(ctx, "notify email sent")
		return finish("delete", w.Store.Delete(ctx, row.EventID))
	}
	if parent.Err() != nil {
		return pollInterval
	}
	reason := resend.Reason(err)
	if !resend.Retryable(err) || row.LastAttempt {
		return fail(reason)
	}
	span.SetStatus(codes.Error, reason)
	logger.WarnContext(ctx, "notify email delayed", "reason", reason)
	return pollInterval
}
