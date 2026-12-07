package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Messaging struct {
	published       metric.Int64Counter
	publishDuration metric.Float64Histogram
}

func newMessaging(meter metric.Meter) (Messaging, error) {
	published, err := meter.Int64Counter(
		"tripgo.events.published",
		metric.WithUnit("{event}"),
		metric.WithDescription("Published trip events"),
	)
	if err != nil {
		return Messaging{}, err
	}
	publishDuration, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Time to publish a message"),
	)
	if err != nil {
		return Messaging{}, err
	}
	return Messaging{published: published, publishDuration: publishDuration}, nil
}

func (m Messaging) Published(ctx context.Context, eventType, result string) {
	m.published.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("result", result),
	))
}

func (m Messaging) PublishDuration(ctx context.Context, topic string, duration time.Duration) {
	m.publishDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", topic),
	))
}
